# Agent notes for this fork

Read [HOMELAB.md](HOMELAB.md) first (what this fork is, branches, versions,
releases), then [AGENTS.md](AGENTS.md) (biptec's code conventions, which
apply in full).

## How work is split

Claude writes the code; the owner reviews every pull request and is
learning provider development through those reviews. So each pull request
comes with an explanation:

- **A change document** `homelab/changes/NNNN-<topic>.md` (next number in
  order), added in the same PR, with a row in the table in
  `homelab/README.md`. [0001-fork-setup.md](homelab/changes/0001-fork-setup.md)
  is the model. For **each change**, cover:
  - what it is, with the relevant diff excerpt;
  - why it's needed;
  - how it works: the Go, Terraform or OPNsense mechanics behind it, from
    first principles, with links to the guides' sections;
  - what to look at in review.

  Then add how it was verified (commands and results), what was
  deliberately left out, and the concepts the PR introduces. Write for a
  reader who knows Terraform as a user but is new to writing providers and
  to Go.
- **The PR body** stays short (summary, changes, verification) and links
  the change document.
- **Keep the guides current:** when a PR teaches something general (a new
  pattern, a pitfall, a tool), add it to
  `homelab/guides/terraform-provider-development.md` or
  `homelab/guides/developing-this-provider.md` in the same PR (the pitfalls
  table especially).
- A pull request in `cjdd10/opnsense-go` gets its change document in this
  repo, in the provider PR that adopts it (or in its own docs-only PR here,
  if no provider change follows).

## Rules

- **Never open a pull request, issue or comment on `biptec/*` or
  `browningluke/*`.** Upstreaming is the owner's call, made per change.
  Pull requests go to this fork's `homelab` branch:
  `gh pr create --repo cjdd10/terraform-provider-opnsense --base homelab`
  (the same for `cjdd10/opnsense-go`).
- Never commit to or push `main` except the fast-forward sync from biptec.
  Never force-push, never merge pull requests: merging is the owner's job.
- This repo is public. No hostnames beyond `registry.kaientai.xyz`, no IPs,
  no API keys or tokens, nothing copied from the homelab's OPNsense config.
- **Acceptance tests create and delete objects.** Run them only against the
  throwaway OPNsense test VM, never the homelab firewall. Anything pointed at
  the real firewall goes through a read-only path (plan/import only, through
  a proxy that refuses writes) and is the owner's to approve.
- Releases are run by the owner (Actions → Release); don't trigger one
  unasked.

## The homelab side

The consumer is the `opnsense/terraform/` root of the owner's private
homelab repo (`~/projects/homelab`), whose issue #200 holds the plan:
fork, registry on GitHub Pages, moving that root to this provider, then the
ACME, HAProxy and interface fixes and their imports. Homelab-side changes
are pull requests in that repo, following its own `CLAUDE.md`.
