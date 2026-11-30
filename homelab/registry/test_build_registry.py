"""Tests for build_registry.py. Need gpg; run with `make python-test`."""

import contextlib
import hashlib
import io
import json
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

import build_registry  # noqa: E402

VERSION = "0.29.45-cjdd.1"
PREFIX = f"terraform-provider-opnsense_{VERSION}"
BASE_URL = "https://example.invalid/releases"


class GPGKey:
    """A throwaway signing key in its own GnuPG home."""

    def __init__(self, root: Path, name: str):
        self.home = root / f"gnupg-{name}"
        self.home.mkdir(mode=0o700)
        self.gpg(
            "--passphrase", "", "--quick-generate-key",
            f"{name} <{name}@example.invalid>", "ed25519", "sign", "never",
        )
        self.public_key = root / f"{name}.asc"
        self.public_key.write_bytes(self.gpg("--armor", "--export").stdout)

    def gpg(self, *args):
        return subprocess.run(
            ["gpg", "--homedir", str(self.home), "--batch", "--pinentry-mode", "loopback", *args],
            capture_output=True, check=True,
        )

    def sign(self, path: Path) -> None:
        self.gpg("--yes", "--output", f"{path}.sig", "--detach-sign", str(path))

    def close(self):
        subprocess.run(["gpgconf", "--homedir", str(self.home), "--kill", "all"], capture_output=True)


@unittest.skipUnless(shutil.which("gpg"), "needs gpg")
class BuildRegistryTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.keys_dir = Path(tempfile.mkdtemp(prefix="registry-keys-"))
        cls.key = GPGKey(cls.keys_dir, "release")
        cls.other_key = GPGKey(cls.keys_dir, "attacker")

    @classmethod
    def tearDownClass(cls):
        cls.key.close()
        cls.other_key.close()
        shutil.rmtree(cls.keys_dir)

    def setUp(self):
        self.root = Path(tempfile.mkdtemp(prefix="registry-test-"))
        self.dist = self.root / "dist"
        self.site = self.root / "site"
        self.dist.mkdir()
        self.site.mkdir()
        self.make_release(VERSION)

    def tearDown(self):
        shutil.rmtree(self.root)

    def make_release(self, version, platforms=("linux_amd64", "linux_arm64", "darwin_arm64"), key=None):
        prefix = f"terraform-provider-opnsense_{version}"
        lines = []
        for platform in platforms:
            name = f"{prefix}_{platform}.zip"
            content = f"zip for {version} {platform}".encode()
            (self.dist / name).write_bytes(content)
            lines.append(f"{hashlib.sha256(content).hexdigest()}  {name}")
        manifest = f"{prefix}_manifest.json"
        manifest_content = json.dumps({"version": 1, "metadata": {"protocol_versions": ["6.0"]}})
        (self.dist / manifest).write_text(manifest_content)
        lines.append(f"{hashlib.sha256(manifest_content.encode()).hexdigest()}  {manifest}")
        sums = self.dist / f"{prefix}_SHA256SUMS"
        sums.write_text("\n".join(lines) + "\n")
        (key or self.key).sign(sums)

    def build(self, version=VERSION, public_key=None):
        return build_registry.build(
            version, self.dist, self.site, public_key or self.key.public_key, BASE_URL
        )

    def read(self, *parts):
        return json.loads(self.site.joinpath(*parts).read_text())

    def test_writes_discovery_versions_and_downloads(self):
        self.build("v" + VERSION)

        self.assertEqual(self.read(".well-known", "terraform.json"), {"providers.v1": "/v1/providers/"})
        self.assertEqual((self.site / "CNAME").read_text(), "registry.kaientai.xyz\n")
        self.assertTrue((self.site / ".nojekyll").is_file())

        versions = self.read("v1", "providers", "cjdd", "opnsense", "versions")
        self.assertEqual(
            versions,
            {"versions": [{
                "version": VERSION,
                "protocols": ["6.0"],
                "platforms": [
                    {"os": "darwin", "arch": "arm64"},
                    {"os": "linux", "arch": "amd64"},
                    {"os": "linux", "arch": "arm64"},
                ],
            }]},
        )

        download = self.read("v1", "providers", "cjdd", "opnsense", VERSION, "download", "linux", "amd64")
        filename = f"{PREFIX}_linux_amd64.zip"
        self.assertEqual(download["filename"], filename)
        self.assertEqual(download["os"], "linux")
        self.assertEqual(download["arch"], "amd64")
        self.assertEqual(download["protocols"], ["6.0"])
        self.assertEqual(download["download_url"], f"{BASE_URL}/{filename}")
        self.assertEqual(download["shasums_url"], f"{BASE_URL}/{PREFIX}_SHA256SUMS")
        self.assertEqual(download["shasums_signature_url"], f"{BASE_URL}/{PREFIX}_SHA256SUMS.sig")
        self.assertEqual(download["shasum"], build_registry.sha256_file(self.dist / filename))
        key = download["signing_keys"]["gpg_public_keys"][0]
        self.assertEqual(key["ascii_armor"], self.key.public_key.read_text())
        self.assertRegex(key["key_id"], r"^[0-9A-F]{16}$")

    def test_manifest_is_not_a_platform(self):
        self.build()
        downloads = self.site / "v1" / "providers" / "cjdd" / "opnsense" / VERSION / "download"
        self.assertEqual(
            sorted(str(p.relative_to(downloads)) for p in downloads.glob("*/*")),
            ["darwin/arm64", "linux/amd64", "linux/arm64"],
        )

    def test_adds_to_existing_versions_newest_first(self):
        for version in ("0.29.45-cjdd.2", "0.29.45-cjdd.10", "0.30.0-cjdd.1"):
            self.make_release(version)
            self.build(version)
        self.build(VERSION)
        self.build(VERSION)  # publishing the same release again changes nothing

        versions = self.read("v1", "providers", "cjdd", "opnsense", "versions")["versions"]
        self.assertEqual(
            [v["version"] for v in versions],
            ["0.30.0-cjdd.1", "0.29.45-cjdd.10", "0.29.45-cjdd.2", "0.29.45-cjdd.1"],
        )

    def test_refuses_signature_by_another_key(self):
        self.make_release(VERSION, key=self.other_key)
        with self.assertRaisesRegex(build_registry.RegistryError, "not a valid signature"):
            self.build()
        self.assertEqual(list(self.site.iterdir()), [])

    def test_refuses_sums_changed_after_signing(self):
        sums = self.dist / f"{PREFIX}_SHA256SUMS"
        sums.write_text(sums.read_text().replace("linux_amd64", "linux_386"))
        with self.assertRaisesRegex(build_registry.RegistryError, "not a valid signature"):
            self.build()

    def test_refuses_zip_that_does_not_match_its_hash(self):
        (self.dist / f"{PREFIX}_linux_arm64.zip").write_bytes(b"something else")
        with self.assertRaisesRegex(build_registry.RegistryError, "does not match its hash"):
            self.build()
        self.assertEqual(list(self.site.iterdir()), [])

    def test_refuses_missing_zip(self):
        (self.dist / f"{PREFIX}_darwin_arm64.zip").unlink()
        with self.assertRaisesRegex(build_registry.RegistryError, "missing release file"):
            self.build()

    def test_refuses_to_change_a_published_version(self):
        self.build()
        # The same version rebuilt with different zips, validly signed.
        for path in self.dist.iterdir():
            path.unlink()
        self.make_release(VERSION)
        zip_path = self.dist / f"{PREFIX}_linux_amd64.zip"
        zip_path.write_bytes(b"rebuilt")
        sums = self.dist / f"{PREFIX}_SHA256SUMS"
        lines = [
            f"{hashlib.sha256(b'rebuilt').hexdigest()}  {zip_path.name}" if zip_path.name in line else line
            for line in sums.read_text().splitlines()
        ]
        sums.write_text("\n".join(lines) + "\n")
        self.key.sign(sums)
        with self.assertRaisesRegex(build_registry.RegistryError, "already published"):
            self.build()

    def test_refuses_key_file_with_two_keys(self):
        both = self.root / "both.asc"
        both.write_text(self.key.public_key.read_text() + self.other_key.public_key.read_text())
        with self.assertRaisesRegex(build_registry.RegistryError, "exactly one public key"):
            self.build(public_key=both)

    def test_rejects_malformed_version(self):
        for bad in ("0.29", "v0.29.45_cjdd", "latest"):
            with self.assertRaises(build_registry.RegistryError):
                build_registry.normalise_version(bad)

    def test_main_reports_errors_without_traceback(self):
        (self.dist / f"{PREFIX}_SHA256SUMS.sig").unlink()
        stderr = io.StringIO()
        with contextlib.redirect_stderr(stderr):
            code = build_registry.main([
                "--version", VERSION, "--dist", str(self.dist), "--site", str(self.site),
                "--public-key", str(self.key.public_key),
            ])
        self.assertEqual(code, 1)
        self.assertIn("missing release file", stderr.getvalue())


class SemverKeyTest(unittest.TestCase):
    def test_precedence(self):
        ordered = ["0.29.45-cjdd.1", "0.29.45-cjdd.2", "0.29.45-cjdd.10", "0.29.45", "0.29.46-cjdd.1", "1.0.0"]
        self.assertEqual(sorted(reversed(ordered), key=build_registry.semver_key), ordered)


if __name__ == "__main__":
    unittest.main()
