#!/usr/bin/env python3
"""Write the static files of this fork's provider registry for one release.

The registry at registry.kaientai.xyz is a set of JSON files on the gh-pages
branch, served by GitHub Pages. They describe the release; the zips, SHA256SUMS
and its signature stay on the GitHub release, and the files point at them.
See homelab/registry/README.md for the layout and how it's published.

Usage (the release workflow's `registry` job runs it like this):

    build_registry.py --version v0.29.45-cjdd.1 --dist dist --site site

`--dist` holds the release's files (goreleaser's dist/, or the assets
downloaded from the GitHub release); `--site` is a checkout of gh-pages, which
is updated in place. Nothing is written unless SHA256SUMS is signed by the
public key, every zip matches its hash, and an existing version would get the
same hashes back.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import subprocess
import sys
import tempfile
from pathlib import Path

PROJECT = "terraform-provider-opnsense"
DEFAULT_REPO = "cjdd10/terraform-provider-opnsense"
DEFAULT_HOSTNAME = "registry.kaientai.xyz"
DEFAULT_NAMESPACE = "cjdd"
DEFAULT_TYPE = "opnsense"
DEFAULT_PUBLIC_KEY = Path(__file__).resolve().parent / "signing-key.asc"

VERSION_RE = re.compile(r"\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?")


class RegistryError(Exception):
    """A release that must not be published."""


def normalise_version(version: str) -> str:
    """Return the version without its tag's leading "v"."""
    bare = version[1:] if version.startswith("v") else version
    if not VERSION_RE.fullmatch(bare):
        raise RegistryError(f"not a MAJOR.MINOR.PATCH[-PRERELEASE] version: {version}")
    return bare


def semver_key(version: str) -> tuple:
    """Sort key following semver precedence (build metadata is not used)."""
    core, _, pre = version.partition("-")
    major, minor, patch = (int(part) for part in core.split("."))
    if not pre:
        # A release sorts after all of its pre-releases.
        return (major, minor, patch, 1, ())
    identifiers = tuple(
        (0, int(part), "") if part.isdigit() else (1, 0, part) for part in pre.split(".")
    )
    return (major, minor, patch, 0, identifiers)


def parse_sha256sums(text: str) -> dict[str, str]:
    """Map file name to hex SHA-256, from a `sha256sum`-style file."""
    sums = {}
    for number, line in enumerate(text.splitlines(), start=1):
        if not line.strip():
            continue
        match = re.fullmatch(r"([0-9a-f]{64})\s+\*?(\S+)", line.strip())
        if not match:
            raise RegistryError(f"SHA256SUMS line {number} is malformed")
        sums[match.group(2)] = match.group(1)
    return sums


def zip_platforms(sums: dict[str, str], version: str) -> list[tuple[str, str, str]]:
    """The (os, arch, zip file name) of every provider zip in SHA256SUMS."""
    pattern = re.compile(rf"{PROJECT}_{re.escape(version)}_([a-z0-9]+)_([a-z0-9]+)\.zip")
    platforms = []
    for filename in sorted(sums):
        match = pattern.fullmatch(filename)
        if match:
            platforms.append((match.group(1), match.group(2), filename))
    if not platforms:
        raise RegistryError(f"SHA256SUMS lists no {PROJECT} {version} zips")
    return platforms


def read_protocols(manifest: Path) -> list[str]:
    """The plugin protocol versions from the release's manifest.json."""
    data = json.loads(manifest.read_text())
    protocols = data.get("metadata", {}).get("protocol_versions")
    if not protocols or not all(isinstance(p, str) for p in protocols):
        raise RegistryError(f"{manifest.name} has no metadata.protocol_versions")
    return protocols


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for block in iter(lambda: handle.read(1 << 20), b""):
            digest.update(block)
    return digest.hexdigest()


def check_signature(public_key: Path, sums: Path, signature: Path) -> str:
    """Check that `signature` is a valid signature of `sums` by `public_key`.

    Uses a throwaway GnuPG home, so the caller's keyrings are neither read
    nor changed. Returns the key's fingerprint.
    """
    with tempfile.TemporaryDirectory(prefix="registry-gpg-") as home:
        gpg = ["gpg", "--homedir", home, "--batch", "--no-tty"]
        try:
            imported = subprocess.run(
                gpg + ["--import", str(public_key)], capture_output=True, text=True
            )
            if imported.returncode != 0:
                raise RegistryError(f"{public_key.name} is not a usable public key")
            listing = subprocess.run(
                gpg + ["--with-colons", "--list-keys"],
                capture_output=True, text=True, check=True,
            ).stdout.splitlines()
            # A "fpr" record follows each "pub" (primary key) and "sub" record.
            primaries = [
                listing[i + 1].split(":")[9]
                for i, line in enumerate(listing[:-1])
                if line.startswith("pub:") and listing[i + 1].startswith("fpr:")
            ]
            if len(primaries) != 1:
                raise RegistryError(
                    f"{public_key.name} must hold exactly one public key, found {len(primaries)}"
                )
            fingerprint = primaries[0]

            verified = subprocess.run(
                gpg + ["--status-fd", "1", "--verify", str(signature), str(sums)],
                capture_output=True, text=True,
            )
            # VALIDSIG <signing key fpr> <date> ... <primary key fpr>
            valid = [
                line.split()
                for line in verified.stdout.splitlines()
                if line.startswith("[GNUPG:] VALIDSIG ")
            ]
            if verified.returncode != 0 or not valid or valid[0][-1] != fingerprint:
                raise RegistryError(
                    f"{signature.name} is not a valid signature of {sums.name} "
                    f"by key {fingerprint}"
                )
            return fingerprint
        finally:
            subprocess.run(
                ["gpgconf", "--homedir", home, "--kill", "all"], capture_output=True
            )


def write_json(path: Path, data: dict) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(data, indent=2) + "\n")


def build(
    version: str,
    dist: Path,
    site: Path,
    public_key: Path,
    download_base_url: str,
    hostname: str = DEFAULT_HOSTNAME,
    namespace: str = DEFAULT_NAMESPACE,
    provider_type: str = DEFAULT_TYPE,
) -> list[Path]:
    """Add one release to the registry files in `site`. Returns the files written."""
    version = normalise_version(version)
    prefix = f"{PROJECT}_{version}"
    sums_path = dist / f"{prefix}_SHA256SUMS"
    sig_path = dist / f"{prefix}_SHA256SUMS.sig"
    manifest_path = dist / f"{prefix}_manifest.json"
    for required in (sums_path, sig_path, manifest_path):
        if not required.is_file():
            raise RegistryError(f"missing release file: {required}")

    # 1. Everything is checked before anything is written.
    fingerprint = check_signature(public_key, sums_path, sig_path)
    sums = parse_sha256sums(sums_path.read_text())
    platforms = zip_platforms(sums, version)
    for _, _, filename in platforms:
        zip_path = dist / filename
        if not zip_path.is_file():
            raise RegistryError(f"missing release file: {zip_path}")
        if sha256_file(zip_path) != sums[filename]:
            raise RegistryError(f"{filename} does not match its hash in SHA256SUMS")
    protocols = read_protocols(manifest_path)

    provider_dir = site / "v1" / "providers" / namespace / provider_type
    base = download_base_url.rstrip("/")
    signing_keys = {
        "gpg_public_keys": [
            {
                # The long key ID: the last 16 hex digits of the fingerprint.
                "key_id": fingerprint[-16:],
                "ascii_armor": public_key.read_text(),
            }
        ]
    }

    downloads = {}
    for os_name, arch, filename in platforms:
        path = provider_dir / version / "download" / os_name / arch
        if path.is_file():
            # A published version's hashes are in users' lock files: they
            # must never change.
            published = json.loads(path.read_text()).get("shasum")
            if published != sums[filename]:
                raise RegistryError(
                    f"{version} {os_name}_{arch} is already published with "
                    f"shasum {published}, refusing to replace it with {sums[filename]}"
                )
        downloads[path] = {
            "protocols": protocols,
            "os": os_name,
            "arch": arch,
            "filename": filename,
            "download_url": f"{base}/{filename}",
            "shasums_url": f"{base}/{sums_path.name}",
            "shasums_signature_url": f"{base}/{sig_path.name}",
            "shasum": sums[filename],
            "signing_keys": signing_keys,
        }

    # 2. Write: the download files, then the version list, then the fixed files.
    written = []
    for path, data in downloads.items():
        write_json(path, data)
        written.append(path)

    versions_path = provider_dir / "versions"
    existing = json.loads(versions_path.read_text()) if versions_path.is_file() else {}
    entries = [v for v in existing.get("versions", []) if v.get("version") != version]
    entries.append(
        {
            "version": version,
            "protocols": protocols,
            "platforms": [{"os": o, "arch": a} for o, a, _ in platforms],
        }
    )
    entries.sort(key=lambda v: semver_key(v["version"]), reverse=True)
    write_json(versions_path, {"versions": entries})
    written.append(versions_path)

    discovery = site / ".well-known" / "terraform.json"
    write_json(discovery, {"providers.v1": "/v1/providers/"})
    written.append(discovery)

    # GitHub Pages: the custom domain, and no Jekyll (which would leave out
    # .well-known, like every other dot-folder).
    (site / "CNAME").write_text(hostname + "\n")
    (site / ".nojekyll").write_text("")
    written += [site / "CNAME", site / ".nojekyll"]
    return written


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    parser.add_argument("--version", required=True, help="release tag or version, e.g. v0.29.45-cjdd.1")
    parser.add_argument("--dist", required=True, type=Path, help="directory with the release's files")
    parser.add_argument("--site", required=True, type=Path, help="gh-pages checkout to update")
    parser.add_argument("--public-key", type=Path, default=DEFAULT_PUBLIC_KEY,
                        help="ASCII-armored public key that signed SHA256SUMS (default: %(default)s)")
    parser.add_argument("--repo", default=DEFAULT_REPO,
                        help="GitHub repo whose release holds the zips (default: %(default)s)")
    parser.add_argument("--download-base-url",
                        help="where the release files are served (default: the GitHub release of --repo)")
    parser.add_argument("--hostname", default=DEFAULT_HOSTNAME, help="registry hostname, for CNAME (default: %(default)s)")
    parser.add_argument("--namespace", default=DEFAULT_NAMESPACE, help="default: %(default)s")
    parser.add_argument("--type", dest="provider_type", default=DEFAULT_TYPE, help="default: %(default)s")
    args = parser.parse_args(argv)

    try:
        version = normalise_version(args.version)
        base = args.download_base_url or (
            f"https://github.com/{args.repo}/releases/download/v{version}"
        )
        written = build(
            version, args.dist, args.site, args.public_key, base,
            args.hostname, args.namespace, args.provider_type,
        )
    except RegistryError as error:
        print(f"build_registry: {error}", file=sys.stderr)
        return 1
    for path in written:
        print(path.relative_to(args.site))
    return 0


if __name__ == "__main__":
    sys.exit(main())
