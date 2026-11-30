# 0001: Setting up the fork

**PR:** [#1](https://github.com/cjdd10/terraform-provider-opnsense/pull/1) ·
**Phase:** 1 of the homelab plan · **Provider code changed:** none. The
built provider is still exactly biptec v0.29.45.

This PR makes the fork buildable and releasable as the homelab's own
provider, without changing what the provider does. Each change below covers
what it is, why, and how it works.

## 1. `go.mod` / `go.sum`: our own copy of the API client

```diff
+replace github.com/biptec/opnsense-go => github.com/cjdd10/opnsense-go v0.0.0-20261120223100-a512b599bb1a
```

**What.** The provider depends on biptec's API client
(`github.com/biptec/opnsense-go`). A `replace` directive tells the Go
toolchain to take that module's source from somewhere else, here our fork,
while the code keeps importing it under biptec's name.

**Why.** Most of the fixes the homelab needs are in the client: the
interface-assignment read failure, for one, is a wrong field type in
opnsense-go. Without our own copy, every client fix would wait on biptec
accepting it.

**How it works.**

- `v0.0.0-20261120223100-a512b599bb1a` is a **pseudo-version**: Go's name for
  "this exact commit, which has no version tag". It reads as
  `v0.0.0-<commit time, UTC>-<12-character commit hash>`. Commit `a512b59` is
  the head of our fork's `homelab` branch, which is also exactly the commit
  biptec's provider already pins (`v0.29.2-0.20261120223100-a512b599bb1a` in
  the `require` line). So the code compiled is identical; only where Go
  downloads it from changes.
- The `require` line still names biptec's module and version. That's
  expected: `require` says *what* the code needs, `replace` says *where to
  get it*.
- `go.sum` holds the checksums of every module downloaded. `go mod tidy`
  dropped biptec's client entries (including two stale ones from older
  commits) and added ours (`github.com/cjdd10/opnsense-go
  … h1:…` and its `/go.mod` line). Go checks these hashes on every build, so
  nobody can swap the code under that version later.
- When a client fix is merged into opnsense-go's `homelab` branch, the
  provider moves to it with
  `go mod edit -replace github.com/biptec/opnsense-go=github.com/cjdd10/opnsense-go@homelab && go mod tidy`,
  which resolves `@homelab` to the new commit's pseudo-version.

**Review:** the `replace` points at `cjdd10/opnsense-go`, and its hash
(`a512b599bb1a`) matches the one in the `require` line.

## 2. `.goreleaser.yml`: three platforms instead of fifteen

```diff
     goos:
-      - freebsd
-      - windows
       - linux
       - darwin
     goarch:
       - amd64
-      - '386'
-      - arm
       - arm64
     ignore:
       - goos: darwin
-        goarch: '386'
-      - goos: windows
-        goarch: arm
+        goarch: amd64
```

**What.** [GoReleaser](https://goreleaser.com) is the tool that turns a
tagged commit into a release. It cross-compiles the binary for each
OS/architecture pair, zips each one with the names Terraform expects, writes
`SHA256SUMS`, signs it with GPG and uploads it all to a GitHub release. The
`builds` section lists the targets: every `goos` × `goarch` combination,
minus the `ignore` list.

**Why.** biptec publishes for everyone (FreeBSD, Windows, 32-bit…). The
homelab runs three:

| Target | Where |
|---|---|
| `linux_amd64` | ops-fedora (where `tofu` runs by hand) |
| `linux_arm64` | the Forgejo runner on the OCI host (CI plans and applies) |
| `darwin_arm64` | the Mac |

`linux`/`darwin` × `amd64`/`arm64` gives four; the `ignore` drops
`darwin_amd64` (Intel Macs). Fewer targets mean faster releases and fewer
files to publish to the registry.

**Worth knowing.** A platform missing from a release can't be installed
there at all, and a lock file made without its hash fails `tofu init` on
that machine. Adding a platform later is one line here plus a new release.

**Review:** `goreleaser check` validated the file, and a local snapshot
build (below) produced exactly the three targets.

## 3. `.github/workflows/release.yml`: release from `homelab`

```diff
-    if: github.ref == 'refs/heads/main'
+    if: github.ref == 'refs/heads/homelab'
 …
-      - name: Checkout main
+      - name: Checkout homelab
 …
-          ref: main
+          ref: homelab
```

**What.** biptec's release workflow is triggered by hand (**Actions →
Release → Run workflow**) with a version as input. It:

1. checks out the release branch with full history;
2. refuses if the tag or a published release already exists;
3. creates the tag locally (GoReleaser pushes it together with a *draft*
   release, so a half-finished upload never looks like a real release);
4. imports the GPG key from the repo secrets `GPG_PRIVATE_KEY` and
   `PASSPHRASE`;
5. runs GoReleaser, which builds, signs, uploads, then publishes the draft.

**Why.** In this fork `main` is a pure copy of biptec and never has our
changes. Releasing from it would ship biptec's code without our fixes. The
`if:` makes the job refuse to run from any other branch, and `ref:` makes
sure it builds `homelab` even if the workflow is started from elsewhere.

**Also checked:** the workflow's tag pattern
`^v[0-9]+\.[0-9]+\.[0-9]+([-.][0-9A-Za-z.-]+)?$` already accepts our
`v0.29.45-cjdd.1` style, so no change was needed there.

**Not yet usable.** GitHub Actions isn't on for this fork yet, and the GPG
secrets don't exist. Both come in phase 2.

## 4. `mise.toml`: pinned tools

```toml
[tools]
go = "1.25.8"
goreleaser = "2.17.1"
```

**What.** [mise](https://mise.jdx.dev) installs and selects tool versions
per directory, the same way the homelab repo pins OpenTofu.

**Why these versions.** Go 1.25.8 is what `go.mod` declares (`go 1.25.8`),
and GoReleaser 2.17.1 is what the release workflow uses, so a local
`goreleaser check` or snapshot behaves like CI. Run things as
`mise exec -- make test`, or activate mise in your shell.

## 5. `HOMELAB.md` and `CLAUDE.md`

- **`HOMELAB.md`**: the fork's own README. It says what the fork is and the
  rules that differ from biptec:
  - branches: `main` mirrors biptec, `homelab` is ours and the default;
  - versions: `v0.29.45-cjdd.N`;
  - how to sync from biptec and where conflicts are likely;
  - releases;
  - which biptec workflows to switch off once Actions is on (their
    acceptance tests need biptec's OPNsense VM images, and one of them runs
    on every `v*` tag, so it would fail on our releases).
    *Corrected in [0003](0003-actions-registration.md): it doesn't, since
    tags created by the release workflow can't start workflows; and these
    can only be disabled once GitHub has registered them.*
- **`CLAUDE.md`**: rules for Claude in this repo. Nothing gets opened on
  biptec or browningluke; pull requests go only to `homelab`; acceptance
  tests run only against the test VM; it's a public repo, so no homelab
  details. Explanations like this one come with every PR.

## 6. `homelab/`: these documents

- `homelab/guides/terraform-provider-development.md`: how providers work in
  general.
- `homelab/guides/developing-this-provider.md`: how this one is built and
  changed.
- `homelab/changes/`: one explanation per PR, starting with this one.

They live outside `docs/` on purpose: `docs/` is generated by
`tfplugindocs` (`make docs`) from `templates/` and the schemas, and it's
what a registry shows to users.

## What was deliberately not changed

- **Workflows are switched off, not deleted.** Deleting biptec's workflow
  files would conflict every time biptec edits them. A disabled workflow is
  a per-repo setting in GitHub that survives syncs. The commands are in
  `HOMELAB.md`.
- **No biptec tags in this repo.** GitHub forked only the `main` branch, so
  the fork has none of biptec's 84 tags. That suits us: the fork only ever
  holds our own `-cjdd.N` tags. Locally, a `biptec` remote has them, so
  `git describe --tags main` says which biptec release `main` is (`v0.29.45`
  today).
- **Module paths stay `github.com/biptec/...`.** See
  [developing-this-provider.md](../guides/developing-this-provider.md#module-paths-stay-biptecs).

## How it was verified

| Check | Result |
|---|---|
| `go build ./...` | OK, with the `replace` in place |
| `go test ./...` (unit tests, no OPNsense) | All pass |
| `goreleaser check` | Config valid |
| `goreleaser build --snapshot --clean` | Builds `darwin_arm64`, `linux_amd64`, `linux_arm64` |
| Fork vs biptec | Both forks' `main` and `homelab` match biptec `main` (`b48943d` = v0.29.45, `a512b59`) |

No CI ran on the PR: Actions is off for the fork, and biptec's push
workflows are limited to `main`.

## Concepts in this PR

- **Go modules:** `require`, `replace`, pseudo-versions, `go.sum`.
- **The release files a registry expects:** zips, `SHA256SUMS`, its
  signature (general guide, section 10).
- **GitHub Actions:** `workflow_dispatch`, branch guards with `if:`, repo
  secrets.
