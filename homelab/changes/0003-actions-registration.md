# 0003: Which workflows run here, corrected

**PR:** [#3](https://github.com/cjdd10/terraform-provider-opnsense/pull/3) ·
**Docs only** · **Provider code changed:** none.

Turning Actions on didn't go as `HOMELAB.md` described. This PR records what
the fork's Actions state really is, and fixes two wrong claims in earlier
documents.

## What was found (2026-11-30)

The owner found Actions already on (the fork had run PR #2's checks) and ran
the disable loop from `HOMELAB.md`. Afterwards, `gh api
repos/cjdd10/terraform-provider-opnsense/actions/workflows` listed:

| Workflow | State |
|---|---|
| `go-generate-check.yml`, `quality.yml`, `release.yml`, `workflow-lint.yml` | active, as intended |
| `terraform-test-pr.yml` | `disabled_manually`: the loop worked for this one |
| `build-opnsense-image.yml`, `terraform-test.yml`, `terraform-test-prerelease.yml` | **absent**: `GET …/actions/workflows/<file>` answers 404 |

(The two `*-reusable.yml` files only run when another workflow calls them, so
they never appear on their own.)

## 1. `HOMELAB.md`: GitHub Actions on this fork

**What.** The section is rewritten: what's on and why, the registration
behaviour below, a loop that tolerates 404, a table of when each disabled
workflow can fire, and opnsense-go's state (Actions off altogether).

**Why.** It said turning Actions on "enables every workflow" and that the
loop disables them. In fact three of the four can't be disabled yet.

**How it works: workflow registration.** A file in `.github/workflows/`
isn't a workflow to GitHub until GitHub has parsed it in the context of an
event. It shows up in the list (and in `gh workflow …`) once one of these
happens:

- an event it listens to occurs, which starts its first run. That's how
  Quality, Go Generate Check, Workflow Linting and PR Tests appeared: PR #2
  triggered them;
- a push to the default branch changes the file. That's most likely how
  `release.yml` appeared without ever running: PR #2's merge changed it.

The fork copied biptec's files without a run or a change, so the other three
have never been seen. Their first run will fail (they need biptec's private
image token, which this repo doesn't have, and they stop there without
touching anything). After that they can be disabled. The new loop sends
`gh`'s 404 errors to `/dev/null` and reports only what it did disable, so it
can be re-run at any time.

**Review:** the trigger table against the workflow files' `on:` blocks.

## 2. Release tags don't trigger workflows

**What.** `HOMELAB.md` and [0001](0001-fork-setup.md) said
`terraform-test-prerelease.yml` would run on our release tags. It won't.
0001 gets a correction note in place, and 0002's "no CI ran" line is fixed
the same way (it ran: Quality, Go Generate Check and Workflow Linting passed,
and Tier 1 skipped its tests).

**How it works.** GitHub Actions deliberately never starts a workflow run
because of something a workflow did with its own `GITHUB_TOKEN`, so that
workflows can't trigger each other in loops. `workflow_dispatch` and
`repository_dispatch` are the only exceptions. Our release workflow creates
the tag locally; goreleaser then creates it on GitHub through the releases
API with `GITHUB_TOKEN`. So the tag push event exists, but no workflow
starts from it. Only a tag pushed by a person (`git push origin v…`) would
start `terraform-test-prerelease.yml`.

The same rule has a flip side for the `registry` job (0002): its push to
`gh-pages` also uses `GITHUB_TOKEN`. GitHub Pages' own deployment is meant
to be an exception, which the second release checks. (It is: on
`v0.29.45-cjdd.2` the deployment started two seconds after the push,
[0005](0005-registry-followups.md).)

## 3. The pitfalls table

Two rows in
[developing-this-provider.md](../guides/developing-this-provider.md#7-pitfalls-seen-so-far):
`gh workflow disable` answering 404, and `push: tags` workflows not running
for release tags.

## How it was verified

| Check | Result |
|---|---|
| `gh api repos/cjdd10/terraform-provider-opnsense/actions/workflows` | The states in the table above |
| `gh api …/actions/workflows/<file>` for the three missing ones | 404 each |
| `gh run view` of PR #2's last PR Tests (Tier 1) run | `detect-changes` succeeded, `test` skipped |
| `gh api …/actions/permissions` (provider) | enabled, all actions allowed; `GITHUB_TOKEN` default read |
| `gh api repos/cjdd10/opnsense-go/actions/permissions` | enabled=false, after the owner turned it off |
| Each workflow's `on:` block, from `homelab` in both repos | The trigger table in `HOMELAB.md` |

## What was deliberately left out

- **Editing biptec's workflow files** to make them skip outside biptec (an
  `if: github.repository == 'biptec/…'`). That would stop the failed first
  runs, but every biptec change to those files would then conflict on sync.
  A few failed runs, one per workflow, are cheaper.
- **Deleting them**, for the same reason.

## Concepts in this PR

- **GitHub Actions:** how workflows get registered; disabled as per-repo
  state; the `GITHUB_TOKEN` no-recursion rule.
