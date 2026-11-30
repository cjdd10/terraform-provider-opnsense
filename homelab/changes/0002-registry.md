# 0002: A registry on GitHub Pages

**PR:** [#2](https://github.com/cjdd10/terraform-provider-opnsense/pull/2) ·
**Phase:** 2 of the homelab plan · **Provider code changed:** none.

After this PR, a release does two things: goreleaser publishes the signed
zips as a GitHub release (unchanged), and a new job writes the registry files
that let `tofu init` install them from `registry.kaientai.xyz/cjdd/opnsense`.
Nothing is live until the owner turns on Actions and Pages and cuts the first
release (phase 3).

## 1. `homelab/registry/build_registry.py`: the registry's files

```python
def build(version, dist, site, public_key, download_base_url, ...):
    # 1. Everything is checked before anything is written.
    fingerprint = check_signature(public_key, sums_path, sig_path)
    ...
    # 2. Write: the download files, then the version list, then the fixed files.
```

**What.** A script that takes one release's files (the zips, `SHA256SUMS`,
its `.sig` and the manifest) and adds that release to a checkout of the
`gh-pages` branch, in the layout OpenTofu's registry client expects.

**Why.** OpenTofu installs a provider from a registry, and a registry is just
three kinds of URLs. They can be plain files, so GitHub Pages can serve
them for free with HTTPS, and no server needs to run in the homelab.

**How it works: the provider registry protocol.** A source address
`registry.kaientai.xyz/cjdd/opnsense` is `<hostname>/<namespace>/<type>`.
`tofu init` makes these requests, all `GET`s (the general guide,
[section 10](../guides/terraform-provider-development.md#how-tofu-init-finds-a-provider)):

| # | URL | Our file | Answers |
|---|---|---|---|
| 1 | `https://registry.kaientai.xyz/.well-known/terraform.json` | `{"providers.v1": "/v1/providers/"}` | *Service discovery*: where this host keeps its provider API. The same host could serve modules (`modules.v1`) or a login service. |
| 2 | `…/v1/providers/cjdd/opnsense/versions` | every version, its protocols and platforms | Which versions exist. OpenTofu picks one that satisfies the `version` constraint *and* has the current platform. |
| 3 | `…/v1/providers/cjdd/opnsense/0.29.45-cjdd.1/download/linux/amd64` | one JSON per platform | Where the zip is, its SHA-256, where `SHA256SUMS` and its signature are, and the public key to check them with |

Then OpenTofu downloads the zip from GitHub (the URL in file 3), and checks,
in order:

1. that `SHA256SUMS` contains the same hash for this zip as the registry's
   `shasum` field;
2. that the signature is a valid signature of `SHA256SUMS` by one of the
   keys in `signing_keys`;
3. that the zip's own SHA-256 is the one listed.

So the signature vouches for `SHA256SUMS`, and `SHA256SUMS` vouches for
every zip. OpenTofu enforces this for every registry except
`registry.opentofu.org`: an unsigned provider from our host isn't installed
at all.

**What the script does on top.** It refuses to write anything unless the
release passes the same checks first: the signature is valid *for the key in
`signing-key.asc`* (so a mismatch between the repo's public key and the
secret is caught at release time, not by every user's `tofu init`), every
zip matches its hash, and an already-published version would get the same
hashes. That last one matters because users' `.terraform.lock.hcl` files
record those hashes: a version whose zips changed would fail `tofu init`
everywhere it's locked.

Smaller points:

- `key_id` is the long key ID, the last 16 hex digits of the fingerprint.
  OpenTofu only prints it (`signed, key ID …`); the check uses `ascii_armor`.
- `versions` is upserted (added or replaced), not overwritten, and sorted
  newest first by semver rules, so `0.29.45-cjdd.10` sorts after `-cjdd.2`
  (numeric identifiers compare as numbers).
- Each download file embeds its own copy of the public key. A future key
  rotation won't touch older versions, which keep installing with the key
  that signed them.
- `CNAME` tells Pages the custom domain; `.nojekyll` turns off Jekyll, which
  Pages runs by default and which leaves out every path starting with a dot,
  `.well-known` included.
- `gpg` runs with `--homedir` set to a temporary folder, so the runner's (or
  your) keyring is neither read nor changed, and `gpgconf --kill all` stops
  the agent it may have started, so nothing outlives the folder.

**Review:** `check_signature` (it compares the primary-key fingerprint from
`VALIDSIG`, the last field, with the one in the key file, so a signature by
*any other* key fails even if it's valid), and the order in `build()`: all
checks, then all writes.

## 2. `homelab/registry/test_build_registry.py` and `Makefile`

```diff
 python-test:
 	PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts -p 'test_*.py'
+	PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s homelab/registry -p 'test_*.py'
```

**What.** 12 tests with Python's built-in `unittest`, run by `make
python-test`, which `make check` and the Quality workflow already run on
every PR.

**How they work.** `setUpClass` makes two throwaway ed25519 keys ("release"
and "attacker") in temporary GnuPG homes, once for the whole class (key
generation is the slow part). Each test builds a fake release in a temporary
folder: small "zips", a real `SHA256SUMS`, a real detached signature. Then:

| Test | Checks |
|---|---|
| `test_writes_discovery_versions_and_downloads` | Every file's exact content |
| `test_manifest_is_not_a_platform` | `manifest.json` is in `SHA256SUMS` but isn't a platform |
| `test_adds_to_existing_versions_newest_first` | Upsert, semver order, re-publishing is a no-op |
| `test_refuses_signature_by_another_key` | The attacker's valid signature is refused, and nothing is written |
| `test_refuses_sums_changed_after_signing` | Edited `SHA256SUMS` |
| `test_refuses_zip_that_does_not_match_its_hash` | Swapped zip, nothing written |
| `test_refuses_missing_zip` | |
| `test_refuses_to_change_a_published_version` | Same version, new validly signed hashes |
| `test_refuses_key_file_with_two_keys` | `signing-key.asc` must hold one key |
| `test_rejects_malformed_version`, `test_main_reports_errors_without_traceback`, `SemverKeyTest` | Input handling and ordering |

**Why the Makefile.** A one-line addition to biptec's file, so it can
conflict on a sync; HOMELAB.md lists it with the other changed files.

## 3. `.github/workflows/release.yml`: the `registry` job

```yaml
  registry:
    needs: goreleaser
    runs-on: ubuntu-latest
    steps:
      - Checkout the release tag      # refs/tags/<version>: the script and key as released
      - Download the release files    # gh release download → $RUNNER_TEMP/dist
      - Check out gh-pages            # a git worktree; an empty orphan branch the first time
      - Write the registry files      # build_registry.py
      - Push gh-pages                 # commit only if something changed
```

**What.** A second job in the release workflow. `needs: goreleaser` makes it
wait for goreleaser's job and run only if it succeeded.

**Why a separate job, not more steps.** It starts on a fresh runner without
the GPG private key (the key is only imported in the goreleaser job), so the
registry code never runs alongside the key. And if it fails, **Re-run failed
jobs** runs just this job again against the release that's already
published.

**How it works.**

- **Checkout of the tag**, not `homelab`: the script and public key used are
  exactly the ones in the released commit. goreleaser created the remote tag,
  so it exists by the time this job runs.
- **`gh release download`** fetches every asset of the published release,
  including the manifest (goreleaser uploads it as an extra file but never
  writes it to `dist/`). Reading them back from GitHub also checks what users
  will actually download.
- **`git worktree add`** checks out a second branch of the same clone into
  another folder. The first release has no `gh-pages` yet, so
  `--orphan -b gh-pages` starts an empty branch with no history, unrelated
  to `homelab`: Pages serves only these files, not the code.
- **The push** uses the job's `GITHUB_TOKEN` (`contents: write`, already
  granted at the top of the workflow). `actions/checkout` stored it in the
  clone's git config, so a plain `git push` works. Nothing is committed when
  the files are unchanged, which makes a re-run harmless.
- **Inputs go through `env:`**, never `${{ inputs.version }}` inside `run:`.
  GitHub pastes `${{ }}` into the script text before the shell runs it, so a
  crafted input would become shell code. As an environment variable it stays
  data. (The goreleaser job already does this.)

**Review:** the job has no access to the GPG secrets; the `if/else` that
picks an existing or a new `gh-pages`.

## 4. `homelab/registry/signing-key.asc`: the public key

**What.** The ASCII-armored public half of the fork's signing key:

| | |
|---|---|
| Fingerprint | `F8AAAF798BA7F0F66D5835076CCD50BF4310DFD0` |
| Key ID (what `tofu init` prints) | `6CCD50BF4310DFD0` |
| Type | RSA 4096, sign and certify, no expiry |
| User ID | `terraform-provider-opnsense (cjdd10 release signing)` and the account's GitHub noreply address |

The owner created it on 2026-11-30 with the homelab repo's
`opnsense/scripts/provider-signing-key.sh`, which put the private half in
this repo's Actions secrets (`GPG_PRIVATE_KEY`, `PASSPHRASE`), a backup in
SOPS, and wrote this file.

**How the pieces relate.** A GPG key is a pair: the private half makes
signatures, the public half checks them. A *fingerprint* is a hash of the
public key (40 hex digits) and identifies it exactly; the *key ID* is its last
16 digits, shorter but still unique in practice. goreleaser signs with the
private half (imported from the secrets); `build_registry.py` checks against
this file before publishing, and copies it into every download file, where
`tofu init` uses it.

**Why no expiry.** OpenTofu refuses a signature by an expired key, and it
checks each version against the key stored with that version, so an expiry
would one day break installing every old version at once.

**Review:** the fingerprint above matches what the script printed when you
ran it, and `gpg --show-keys homelab/registry/signing-key.asc` shows the same.

## 5. Documentation

- [`homelab/registry/README.md`](../registry/README.md): the files on
  gh-pages, what the script refuses, running it by hand, testing changes.
- [`HOMELAB.md`](../../HOMELAB.md): `gh-pages` in the branch table, the
  release section now ends in the registry, and `Makefile` in the list of
  files likely to conflict on a sync.
- The guides: what `tofu init` verifies and which check catches what, the
  lock file's `zh:` hashes, a CLI-config `host` block to test a registry
  without DNS, and three new pitfalls.

## How it was verified

All on ops-fedora, with a throwaway RSA 4096 key standing in for the real
one.

| Check | Result |
|---|---|
| `make python-test` | 12 new tests pass (and biptec's) |
| `actionlint .github/workflows/release.yml` | Clean |
| `goreleaser release --snapshot --clean` (version forced to `0.29.45-cjdd.0`, `GPG_FINGERPRINT` = throwaway key) | 3 zips, `SHA256SUMS` and `.sig` |
| The job's `Check out gh-pages`, `Write` and `Push` steps, extracted from the workflow file and run against a local bare repo as `origin` | First run creates the orphan `gh-pages` with the 7 files; second run: "already has", no commit |
| Files served over HTTPS (Python `http.server` with a throwaway CA, `SSL_CERT_FILE` for tofu), OpenTofu 1.13.2 (the homelab's) | Extensionless files come back as `application/octet-stream`, as on Pages, and OpenTofu doesn't mind |
| `tofu init`, source `localhost:8443/cjdd/opnsense` (full discovery via `/.well-known`) | `Installed … v0.29.45-cjdd.0 (signed, key ID AF6F7B0C5032A606)` |
| `tofu init`, source `registry.kaientai.xyz/cjdd/opnsense`, redirected by a `host` block | Same |
| `tofu providers lock` for the 3 platforms | 3 `h1:` + 4 `zh:` (every `SHA256SUMS` line); the `zh:` values equal `SHA256SUMS` |
| `tofu providers schema -json` | The installed binary runs: 118 resources |
| `build_registry.py` with the real `signing-key.asc` against that throwaway-signed release | Refused: *not a valid signature … by key F8AAAF79…10DFD0*: it reads the real key and accepts no other |
| The real key | One public key, no private part; its fingerprint equals the SOPS backup's; `GPG_PRIVATE_KEY` and `PASSPHRASE` are set on the fork |

Then each attack, with a fresh root and no lock file:

| Tampering | `tofu init` | Caught by |
|---|---|---|
| None (control) | installs | |
| `SHA256SUMS` signed by another key | **refused**: *not signed with a valid signing key (authentication signature from unknown issuer)* | signature |
| Signature corrupted | **refused**: *invalid signature: RSA verification failure* | signature |
| Signature missing (404) | **refused**: *failed to retrieve cryptographic signature* | signature |
| Zip and its `SHA256SUMS` line swapped | **refused**: *checksum list has unexpected SHA-256 hash* | registry `shasum` vs `SHA256SUMS` |
| Same, plus the registry's `shasum` rewritten to match | **refused**: *invalid signature* | signature (the only check left) |
| Zip replaced, `SHA256SUMS` intact | **refused**: *archive has incorrect checksum* | zip vs `SHA256SUMS` |

After a refusal (checked for the last two rows), `.terraform/` held no
provider binary, only an install lock file, and no `.terraform.lock.hcl` was
written.

CI on this PR (corrected in [0003](0003-actions-registration.md): this
first said no CI ran, as Actions seemed to be off): Quality, Go Generate Check
and Workflow Linting passed; biptec's PR Tests (Tier 1) ran its
change-detection job and skipped its tests.

## What was deliberately left out

- **An index page.** Nobody browses a registry; `/` returns 404.
- **`actions/deploy-pages`** (Pages' "GitHub Actions" source). It would skip
  the branch, but a branch keeps every published file in git history, readable
  and restorable, and lets the script upsert into what's already there.
- **Triggering the Pages build explicitly.** A push to the Pages branch by
  `GITHUB_TOKEN` should start Pages' own build; the second release checks
  that (the first one comes before Pages is on). If it doesn't, the fix is a
  `gh api -X POST repos/{repo}/pages/builds` step with `pages: write`.
  *Checked on `v0.29.45-cjdd.2` ([0005](0005-registry-followups.md)): the
  job pushed `gh-pages` at 10:59:05 and `pages-build-deployment` started at
  10:59:07, so no step is needed.*
- **A way to unpublish a version.** Rare and risky for lock files; by hand on
  gh-pages (the README says how).
- **A network mirror** (`provider_installation { network_mirror {} }`), the
  other static protocol. It needs a CLI config on every machine; a registry
  only needs the source address.

## Concepts in this PR

- **Provider registry protocol:** service discovery, versions, download
  responses; why it can be static.
- **Release signing:** detached GPG signatures, `SHA256SUMS` as the signed
  manifest, key IDs and fingerprints, why keys here don't expire.
- **Lock files:** `zh:` (zip hashes, from the signed `SHA256SUMS`) versus
  `h1:` (unpacked contents, per installed platform).
- **GitHub Actions:** `needs:`, re-running failed jobs, `GITHUB_TOKEN` pushes,
  `${{ }}` versus `env:` in `run:`.
- **Git:** worktrees and orphan branches.
- **GitHub Pages:** branch source, `CNAME`, `.nojekyll`, custom-domain HTTPS.
- **Python:** `unittest`, temporary directories, `subprocess` with
  `--status-fd` to read gpg's machine-readable results.
