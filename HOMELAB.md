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

## Building and testing

Go comes from [mise.toml](mise.toml) (`mise install`). Then, as in AGENTS.md:

```sh
mise exec -- make build     # or: go build ./...
mise exec -- go test ./...  # unit tests, no OPNsense needed
```

Acceptance tests (`make testacc`) **create and delete real objects**: run
them only against a throwaway OPNsense test VM, never against the
homelab's firewall.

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

Turning Actions on for the fork (the Actions tab) enables every workflow.
Most of biptec's need its OPNsense VM images and would only fail or waste
runner time here, so after turning Actions on, disable them (this is
per-repo state, not in git, so it survives syncs):

```sh
for w in build-opnsense-image.yml terraform-test.yml terraform-test-pr.yml terraform-test-prerelease.yml; do
  gh workflow disable "$w" --repo cjdd10/terraform-provider-opnsense
done
```

`terraform-test-prerelease.yml` matters most: it runs the acceptance suite on
every `v*` tag push, release tags included. `quality.yml`,
`go-generate-check.yml`, `workflow-lint.yml` and `release.yml` stay on. In
`cjdd10/opnsense-go`, disable `go-test.yml`, `go-test-pr.yml` and
`go-test-prerelease.yml` the same way.
