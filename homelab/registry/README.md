# The registry at registry.kaientai.xyz

This fork's releases are installed from a provider registry of its own:

```hcl
opnsense = {
  source  = "registry.kaientai.xyz/cjdd/opnsense"
  version = "= 0.29.45-cjdd.1"
}
```

The registry is a handful of static JSON files on the `gh-pages` branch,
served by GitHub Pages under that custom domain. The zips stay on the GitHub
release; the JSON points at them. This folder holds what writes those files:

| File | What |
|---|---|
| `build_registry.py` | Adds one release to a checkout of `gh-pages` (standard library only, plus `gpg`) |
| `test_build_registry.py` | Its unit tests, run by `make python-test` (so by `make check` and the Quality workflow) |
| `signing-key.asc` | The public half of the key that signs releases. Must match the `GPG_PRIVATE_KEY` secret |

The `registry` job in [`release.yml`](../../.github/workflows/release.yml) runs
the script after goreleaser and pushes the result. How it all fits, and why,
is in [change 0002](../changes/0002-registry.md).

## What's on gh-pages

```
.nojekyll                                           empty: stops Pages running Jekyll, which drops dot-folders
CNAME                                               registry.kaientai.xyz: Pages' custom domain
.well-known/terraform.json                          {"providers.v1": "/v1/providers/"}
v1/providers/cjdd/opnsense/versions                 every version, newest first, with its platforms
v1/providers/cjdd/opnsense/<version>/download/<os>/<arch>   one per platform: zip URL, hash, SHA256SUMS + .sig URLs, public key
```

A download file, abridged:

```json
{
  "protocols": ["6.0"],
  "os": "linux",
  "arch": "amd64",
  "filename": "terraform-provider-opnsense_0.29.45-cjdd.1_linux_amd64.zip",
  "download_url": "https://github.com/cjdd10/terraform-provider-opnsense/releases/download/v0.29.45-cjdd.1/terraform-provider-opnsense_0.29.45-cjdd.1_linux_amd64.zip",
  "shasums_url": ".../terraform-provider-opnsense_0.29.45-cjdd.1_SHA256SUMS",
  "shasums_signature_url": ".../terraform-provider-opnsense_0.29.45-cjdd.1_SHA256SUMS.sig",
  "shasum": "<sha256 of the zip>",
  "signing_keys": {"gpg_public_keys": [{"key_id": "<last 16 hex of the fingerprint>", "ascii_armor": "-----BEGIN PGP PUBLIC KEY BLOCK-----..."}]}
}
```

## What the script refuses

Nothing is written unless all of these hold, so a bad release never reaches
the registry:

- `SHA256SUMS.sig` is a valid signature of `SHA256SUMS` by the key in
  `signing-key.asc` (checked in a throwaway GnuPG home);
- every zip listed in `SHA256SUMS` is there and matches its hash;
- the manifest gives the plugin protocol versions;
- a version already in the registry would get exactly the same hashes. Users'
  lock files hold those hashes, so a published version must never change:
  release a new `-cjdd.N` instead.

Publishing the same release twice changes nothing, so re-running the job is
safe.

## Running it by hand

Normally only the release workflow runs it. To republish a release (say
gh-pages was damaged), from a clone of the fork:

```sh
gh release download v0.29.45-cjdd.1 --repo cjdd10/terraform-provider-opnsense --dir /tmp/dist
git worktree add /tmp/site origin/gh-pages
python3 homelab/registry/build_registry.py --version v0.29.45-cjdd.1 --dist /tmp/dist --site /tmp/site
git -C /tmp/site status      # review, then commit and push to gh-pages
```

To drop a version (rarely right: lock files may pin it), delete its folder
and its entry in `versions` on gh-pages by hand.

## Testing a change to this, locally

The change document for this folder ([0002](../changes/0002-registry.md#how-it-was-verified))
has the full run; in short:

1. Build a signed snapshot with a throwaway key: a GnuPG home with a new key,
   `GPG_FINGERPRINT` set, and a copy of `.goreleaser.yml` with
   `snapshot: {version_template: 0.29.45-cjdd.0}`, then
   `goreleaser release --snapshot --clean -f <copy>`. Copy
   `terraform-registry-manifest.json` next to the zips as
   `terraform-provider-opnsense_<version>_manifest.json` (goreleaser only
   uploads it to the release, it doesn't write it to `dist/`).
2. Run the script with `--public-key <throwaway.asc>` and
   `--download-base-url https://localhost:8443/releases/<tag>`, into a folder
   that also holds the release files under `releases/<tag>/`.
3. Serve that folder over HTTPS (a throwaway CA; OpenTofu trusts it through
   `SSL_CERT_FILE`).
4. `tofu init` a root whose source is `localhost:8443/cjdd/opnsense`, which
   goes through `/.well-known`. To use the real address instead, point it
   here from a CLI config file (`TF_CLI_CONFIG_FILE`):

   ```hcl
   host "registry.kaientai.xyz" {
     services = {
       "providers.v1" = "https://localhost:8443/v1/providers/"
     }
   }
   ```
