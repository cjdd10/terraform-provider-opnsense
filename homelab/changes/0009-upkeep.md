# 0009: What follows a sync from biptec

**PR:** [#9](https://github.com/cjdd10/terraform-provider-opnsense/pull/9) ·
**Docs only** · **Phase:** 7 (wrap-up) of the homelab plan · **Provider code
changed:** none.

The homelab's plan ends with "ongoing upkeep, in `HOMELAB.md`": from time to
time, take in biptec's new release and ship it. `HOMELAB.md` already said how
to sync (fast-forward `main`, then a pull request into `homelab`). It now also
says what comes after:

1. **Release** `v<biptec version>-cjdd.1`. The `n` in `-cjdd.N` restarts at 1
   with each biptec release (`HOMELAB.md` → Versions).
2. **Disable the biptec workflows the sync just registered.** The sync's push
   to `main` is the first event that runs `terraform-test.yml` (and maybe
   `build-opnsense-image.yml`). GitHub only lists a workflow after that, so
   only then can the disable loop catch it ([0003](0003-actions-registration.md)).
3. **Move the homelab's pin**, with the lock file remade. `providers lock`
   won't move a locked provider ([0005](0005-registry-followups.md)). Its
   plan must show no changes: a diff is a biptec change in a default or a read
   to look at first. That's how this fork found `ip_protocol` and the forward
   `type` ([0004](0004-unbound-forward-type.md)).

And one sentence of policy: sending a fix of ours to biptec is optional, and
the owner's call each time.

## How it was verified

Proofread against the steps that actually happened on 2026-11-30: five
releases (`-cjdd.1` to `-cjdd.5`), each followed by a homelab pin move whose
plan showed no changes; the workflow registration behaviour in 0003.

## Concepts in this PR

- **Release hygiene for a fork:** what a sync implies downstream, in order.
