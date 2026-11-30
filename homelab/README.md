# Homelab documentation

Documents for this fork, kept apart from biptec's `docs/` (which
`tfplugindocs` generates for the registry). Start with
[HOMELAB.md](../HOMELAB.md) for what the fork is and how it's run.

## Guides

- [Terraform/OpenTofu provider development](guides/terraform-provider-development.md):
  how providers work in general (the plugin protocol, schemas, the CRUD
  contract, import, state upgrades, testing, releasing and installing).
- [Developing this provider](guides/developing-this-provider.md): how this
  one is built (opnsense-go and the provider, the OPNsense API, code
  generation, the service packages), how to make a change end to end, how
  to try a build safely, and the pitfalls found so far.

## Changes

[changes/](changes/) has one document per pull request, explaining in
detail what changed, why and how it works, so a review is also a lesson.
Numbered in the order the PRs were opened.

| # | Pull request | What |
|---|---|---|
| [0001](changes/0001-fork-setup.md) | [#1](https://github.com/cjdd10/terraform-provider-opnsense/pull/1) | Setting up the fork: our opnsense-go, three release targets, releases from `homelab` |
| [0002](changes/0002-registry.md) | [#2](https://github.com/cjdd10/terraform-provider-opnsense/pull/2) | A registry on GitHub Pages: the files, the release job that writes them, the signing key |
| [0003](changes/0003-actions-registration.md) | [#3](https://github.com/cjdd10/terraform-provider-opnsense/pull/3) | Docs: which workflows run here, why three can't be disabled yet, and why release tags trigger nothing |
| [0004](changes/0004-unbound-forward-type.md) | [#4](https://github.com/cjdd10/terraform-provider-opnsense/pull/4), [opnsense-go#1](https://github.com/cjdd10/opnsense-go/pull/1) | `type` (query or DoT) on `opnsense_unbound_forward`, writes routed to the matching endpoint, state upgrade |
| [0005](changes/0005-registry-followups.md) | [#5](https://github.com/cjdd10/terraform-provider-opnsense/pull/5) | Docs: the Pages deploy check settled; lock-file and `replace-provider` lessons from moving the homelab onto the fork |
| [0006](changes/0006-acme-cloudflare.md) | [#6](https://github.com/cjdd10/terraform-provider-opnsense/pull/6), [opnsense-go#2](https://github.com/cjdd10/opnsense-go/pull/2) | ACME: Cloudflare DNS-01 validations (write-only token), three more action types |
| [0007](changes/0007-haproxy-errorfiles-forwarding.md) | [#7](https://github.com/cjdd10/terraform-provider-opnsense/pull/7), [opnsense-go#3](https://github.com/cjdd10/opnsense-go/pull/3) | HAProxy: error-file resource and links, backend forwarding headers, `path*` ACL values |
| [0008](changes/0008-interface-assignments-26-7-6.md) | [#8](https://github.com/cjdd10/terraform-provider-opnsense/pull/8), [opnsense-go#4](https://github.com/cjdd10/opnsense-go/pull/4) | Interface assignments: read OPNsense 26.7.6+, refuse writes on it at plan time |
| [0009](changes/0009-upkeep.md) | [#9](https://github.com/cjdd10/terraform-provider-opnsense/pull/9) | Docs: what follows a biptec sync (release, workflows, the homelab's pin) |

## The registry

[registry/](registry/README.md) holds what publishes each release to
`registry.kaientai.xyz`: the script that writes the registry's files, its
tests, and the public signing key.
