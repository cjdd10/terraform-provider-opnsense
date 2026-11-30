# This fork

A private-use fork of [`biptec/terraform-provider-opnsense`](https://github.com/biptec/terraform-provider-opnsense)
(itself a fork of `browningluke/terraform-provider-opnsense`) for one homelab's
OPNsense. It adds what that firewall needs and the upstreams don't have yet
(ACME `dns_cf` validation and action types, HAProxy error files and backend
forwarding headers, interface assignments on OPNsense 26.7.x), and is a
place to learn provider development. Everything else is biptec's: see
[README.md](README.md), [CONTRIBUTING.md](CONTRIBUTING.md) and
[AGENTS.md](AGENTS.md) for how the code is organised and tested.

It's public because forks of public repos are, not because it's meant for
anyone else: no support, no stability promise, and schemas follow what this
homelab needs.

The API client is forked the same way:
[`cjdd10/opnsense-go`](https://github.com/cjdd10/opnsense-go), wired in
through a `replace` in [go.mod](go.mod).

Guides and a detailed explanation of every change are in
[homelab/](homelab/README.md): how providers work in general, how this one
is built, and one document per pull request.

## Branches

| Branch | What | Moves by |
|---|---|---|
| `main` | Exactly biptec's `main` | Fast-forward from biptec only. Never commit here |
| `homelab` | `main` plus this fork's changes. The default branch; releases are cut from it | Pull requests |
| `gh-pages` | The registry's files, served by GitHub Pages at `registry.kaientai.xyz` ([homelab/registry/](homelab/registry/README.md)). No code, no shared history | The release workflow's `registry` job only |

Work goes on a topic branch off `homelab` and comes back as a pull request
against `homelab` **in this repo**. `gh pr create` on a fork targets the
parent by default, so always pass the repo and base:

```sh
gh pr create --repo cjdd10/terraform-provider-opnsense --base homelab
```

The same goes for `opnsense-go`: a change there gets its own pull request
against its `homelab` branch, and the provider's `replace` moves to the new
commit (`go mod edit -replace github.com/biptec/opnsense-go=github.com/cjdd10/opnsense-go@homelab && go mod tidy`).

## Versions

`v<biptec version>-cjdd.<n>`: `v0.29.45-cjdd.1` is biptec 0.29.45 plus this
fork's changes, release 1. `n` restarts at 1 when `homelab` takes in a new
biptec release. OpenTofu only matches a pre-release on an exact pin, which
is what the consumer wants anyway:

```hcl
opnsense = {
  source  = "registry.kaientai.xyz/cjdd/opnsense"
  version = "= 0.29.45-cjdd.1"
}
```

Only this fork's own `-cjdd.N` tags live in this repo. biptec's tags stay
in a local remote (below) so `git describe` can tell which biptec release
`main` is, and are never pushed here.

## Syncing from biptec

```sh
git remote add biptec https://github.com/biptec/terraform-provider-opnsense.git  # once
git fetch biptec --tags
git switch main && git merge --ff-only biptec/main && git push origin main
git describe --tags main            # the biptec release main is now on
```

Then a pull request merging `main` into `homelab`. Conflicts are most likely
in the files this fork changes: [go.mod](go.mod) and `go.sum` (keep the
`replace`), [.goreleaser.yml](.goreleaser.yml) (keep the three targets),
[.github/workflows/release.yml](.github/workflows/release.yml) (keep
`homelab` and the `registry` job) and [Makefile](Makefile) (keep the
`homelab/registry` line in `python-test`). Sync `opnsense-go` first if the new biptec provider needs a newer
client.

After the merge into `homelab`:

1. **Release** `v<new biptec version>-cjdd.1` (**Actions → Release**; `n`
   restarts at 1 with each biptec release).
2. **Disable** any of biptec's VM workflows that the sync's push to `main`
   just ran (and so registered): the loop in
   [GitHub Actions on this fork](#github-actions-on-this-fork).
3. **The homelab:** a pull request moving `opnsense/terraform` to the new pin,
   with the lock file remade (`rm .terraform.lock.hcl`, then
   `tofu providers lock` for the three platforms). Its plan must show no
   changes; a diff there is a biptec change in defaults or reads to look at
   before merging.

The homelab's monthly update round checks for a new biptec release
(`opnsense/docs/terraform-provider-registry.md` → Upkeep in the homelab
repo). Sending a fix of ours to biptec is optional, and the owner's call each
time.

## Building and testing

Go comes from [mise.toml](mise.toml) (`mise install`). Then, as in AGENTS.md:

```sh
mise exec -- make build     # or: go build ./...
mise exec -- go test ./...  # unit tests, no OPNsense needed
```

Acceptance tests (`make testacc`) **create and delete real objects**: run
them only against a throwaway OPNsense test VM, never against the
homelab's firewall. There's no such VM yet, so changes are checked with unit
tests and a read-only trial against the firewall, and interface assignment
writes are refused on OPNsense 26.7.6+ until a VM can test them
([homelab/changes/0008](homelab/changes/0008-interface-assignments-26-7-6.md#4-lifting-the-refusal-what-a-test-vm-would-give)).

## Releases

The [release workflow](.github/workflows/release.yml) runs by hand
(**Actions → Release → Run workflow** on `homelab`, with the tag as input).
Two jobs run, in order:

1. **goreleaser** builds `linux_amd64`, `linux_arm64` and `darwin_arm64`,
   signs `SHA256SUMS` with the GPG key in the repo secrets `GPG_PRIVATE_KEY`
   and `PASSPHRASE`, and publishes a GitHub release.
2. **registry** downloads that release, checks its signature against
   [homelab/registry/signing-key.asc](homelab/registry/signing-key.asc), and
   adds it to the registry's files on `gh-pages`, which GitHub Pages serves at
   `registry.kaientai.xyz`. If only this job fails, **Re-run failed jobs**
   repeats it safely.

Details: [homelab/registry/README.md](homelab/registry/README.md). The key
itself, its backup and the Pages setup are on the homelab side
(`opnsense/docs/terraform-provider-registry.md` in the homelab repo).

### GitHub Actions on this fork

Actions is on here (all actions allowed, `GITHUB_TOKEN` read-only by default:
`release.yml` asks for `contents: write` itself). `quality.yml`,
`go-generate-check.yml`, `workflow-lint.yml` and `release.yml` are meant to
run. biptec's others need its private OPNsense VM image and would only fail
here, so they're disabled. That's per-repo state, not in git, so it survives
syncs.

**GitHub only lists a workflow once it has seen it**: the first time an event
triggers it, or when a push to the default branch changes the file. Until
then `gh workflow disable` answers 404, so a workflow can't be disabled before
its first run. This loop disables whichever are listed and skips the rest:

```sh
for w in build-opnsense-image.yml terraform-test.yml terraform-test-pr.yml terraform-test-prerelease.yml; do
  gh workflow disable "$w" --repo cjdd10/terraform-provider-opnsense 2>/dev/null && echo "disabled $w"
done
gh workflow list --all --repo cjdd10/terraform-provider-opnsense   # check
```

Run it again whenever one of them shows up in **Actions** with a failed run.
When each can fire:

| Workflow | Trigger | Here |
|---|---|---|
| `terraform-test-pr.yml` | pull requests | Disabled (2026-11-30) |
| `terraform-test.yml` | a push to `main` touching code | The next sync from biptec: one failed run, then disable it |
| `build-opnsense-image.yml` | a push to `main` touching `scripts/upgrade-opnsense.py`; weekly schedule; by hand | A sync or the schedule, the same way |
| `terraform-test-prerelease.yml` | a `v*` tag push | **Not our releases**: goreleaser creates the tag through the API with `GITHUB_TOKEN`, and events caused by that token don't start workflows. Only a tag pushed by hand |

A failed run of these touches nothing: it stops when it can't fetch biptec's
image.

In `cjdd10/opnsense-go`, Actions is off altogether (Settings → Actions →
General → Disable actions): nothing there needs CI yet. When it does, turn it
on and disable `go-test.yml` (runs on a push to `main`, i.e. every sync),
`go-test-pr.yml` (pull requests to `main` only, so never ours) and
`go-test-prerelease.yml` (tags, which we don't push) the same way.
