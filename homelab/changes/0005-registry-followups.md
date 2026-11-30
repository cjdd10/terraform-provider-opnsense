# 0005: Follow-ups from the first two releases

**PR:** [#5](https://github.com/cjdd10/terraform-provider-opnsense/pull/5) ·
**Docs only** · **Provider code changed:** none.

Two things learned while moving the homelab onto this fork (its phase 4 and
step 6d) are recorded here, and one open question from 0002 is closed.

## 1. The Pages deploy needs no extra step (0002, 0003)

**What.** 0002 left one thing unchecked: whether the `registry` job's push
to `gh-pages`, made with the workflow's `GITHUB_TOKEN`, makes GitHub Pages
redeploy. Events caused by that token normally start no workflows (0003).
The first release couldn't tell, because Pages was only turned on after it.

**Found on `v0.29.45-cjdd.2`:** the job pushed `gh-pages` (commit `01c56f9`)
at 10:59:05, and `pages-build-deployment` ran at 10:59:07 and succeeded. The
registry listed the new version right after. So Pages' branch deployment is
an exception to the no-trigger rule, and no explicit `pages/builds` call is
needed. 0002 and 0003 get a note saying so.

## 2. Bumping a locked provider (the guides)

**What.** Moving the homelab from `0.29.45-cjdd.1` to `-cjdd.2`, after
changing the pin:

```
$ tofu providers lock -platform=linux_amd64 …
Error: Could not retrieve providers for locking
- registry.kaientai.xyz/cjdd/opnsense: locked provider
registry.kaientai.xyz/cjdd/opnsense 0.29.45-cjdd.1 does not match configured
version constraint 0.29.45-cjdd.2; must use tofu init -upgrade to allow
selection of new versions.
```

**Why.** The lock file's job is to keep a provider on the version it
records. `providers lock` only adds hashes, for more platforms or for
providers not locked yet. It never chooses a different version: that's
`tofu init -upgrade`'s job. So a bump is: remove the provider's block (the
homelab's lock file holds only this provider, so the whole file), then
`providers lock` for every platform.

The general guide's lock-file section now says this, the pitfalls table has
a row, and the homelab's `opnsense/terraform/README.md` already has the
exact command.

## 3. The state names providers too (the guides)

**What.** When the homelab's root switched its `source` from browningluke to
this fork, CI's `tofu init` installed **both**. The configuration asked for
the fork; the state, still written with browningluke's address, asked for
browningluke. Only after `tofu state replace-provider` did `init` install the
fork alone.

**Why it matters.** A plan can look fine before the move (OpenTofu plans
resources in the configuration with the configured provider, and the
Framework drops state attributes the new schema doesn't have, 0004). But the
state still depends on the old provider, which would have to stay
installable. `replace-provider` is what ends that. It's now a paragraph in
the general guide and a row in the pitfalls table.

## How it was verified

| Check | Result |
|---|---|
| `gh run list` / `gh api …/commits?sha=gh-pages` around the `-cjdd.2` release | `Publish v0.29.45-cjdd.2` at 10:59:05, `pages-build-deployment` success at 10:59:07 |
| `curl https://registry.kaientai.xyz/v1/providers/cjdd/opnsense/versions` | Lists `0.29.45-cjdd.2` and `-cjdd.1` |
| The `providers lock` error | Reproduced as quoted, in the homelab PR that moved to `-cjdd.2` |
| The double install | CI's plan logs in the homelab's switch PR, before and after `replace-provider` |

## Concepts in this PR

- **Lock files:** recording versus choosing a version; `-upgrade`.
- **State:** each resource records its provider's full address;
  `replace-provider`.
