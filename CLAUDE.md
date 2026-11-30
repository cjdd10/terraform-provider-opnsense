# Agent notes for this fork

Read [HOMELAB.md](HOMELAB.md) first (what this fork is, branches, versions,
releases), then [AGENTS.md](AGENTS.md) (biptec's code conventions, which
apply in full).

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
