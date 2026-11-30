# 0006: ACME validations with Cloudflare, more action types

**PRs:** [#6](https://github.com/cjdd10/terraform-provider-opnsense/pull/6)
here, and [cjdd10/opnsense-go#2](https://github.com/cjdd10/opnsense-go/pull/2)
for the client · **Phase:** 6a of the homelab plan · **Provider code
changed:** `opnsense_acme_validation` and `opnsense_acme_action`.

The homelab's ACME setup has one DNS-01 validation through Cloudflare and a
"Restart HAProxy" action. The read-only trial of biptec 0.29.45 refused both
at import:

```
Attribute dns_service value must be one of: ["dns_nsupdate"], got: "dns_cf"
Attribute type value must be one of: ["configd_restart_gui"], got: "configd_restart_haproxy"
```

After this change all 7 ACME objects (settings, account, 2 certificates, the
validation, 2 actions) import with no changes.

## Background: what OPNsense keeps, and what it shows

Two facts shape the design. Both were checked on the live firewall through
the read-only guard and in os-acme-client's model (`AcmeClient.xml`).

- **A validation has one set of fields per DNS provider**, all in one
  record: `dns_nsupdate_*` for RFC2136, `dns_cf_*` for Cloudflare, and so
  on for ~150 providers. `dns_service` says which set is in use. The live
  validation is `dns_service = dns_cf` with only `dns_cf_token` set (no
  email, global key, account ID or zone ID).
- **OPNsense returns secrets in clear text on a GET.** The token comes back
  as-is from `validations/get`. So the provider must never copy it into
  state, which is what biptec already does for `dns_nsupdate_key`.

And one fact about how writes work, which makes the "keep the token" logic
below necessary:

- **opnsense-go sends every field its struct has**, and OPNsense's
  `setBase` overwrites exactly the fields it receives, keeping the rest. A
  field the client doesn't know about is safe from updates; a field it knows
  about but isn't given is sent empty, and **blanked**.

## 1. opnsense-go: the Cloudflare fields (cjdd10/opnsense-go#2)

```diff
       - {name: DNSNsupdateKey, type: string, key: dns_nsupdate_key}
+      - {name: DNSCfToken, type: string, key: dns_cf_token}
+      - {name: DNSCfAccountID, type: string, key: dns_cf_account_id}
+      - {name: DNSCfZoneID, type: string, key: dns_cf_zone_id}
```

**What.** Three fields on `Validation`, named as in os-acme-client's model.
`make all` regenerated `pkg/acmeclient/validation.go`.

**Why only these.** Because of the "every field is sent" rule above: a
field added to the struct but not set by the provider would be sent empty on
every update. The legacy email + global API key pair (`dns_cf_email`,
`dns_cf_key`) is deliberately left out. Scoped tokens are what Cloudflare
recommends, and what the homelab uses (`cloudflare/tokens/`, one DNS-edit
token per consumer).

**Test:** `TestValidationCloudflareWireContract` (fake server): the token,
account and zone go out on add and come back on get; the two legacy fields
are never in the body.

## 2. `opnsense_acme_validation`: Cloudflare, schema version 1

```hcl
resource "opnsense_acme_validation" "cloudflare_dns" {
  name        = "Cloudflare DNS"
  dns_service = "dns_cf"
  # dns_cf_token: write-only; only needed to create or to rotate
}
```

**What changed in the schema** (`schema.go`):

| Attribute | Before | After |
|---|---|---|
| `dns_service` | `OneOf("dns_nsupdate")` | `OneOf("dns_nsupdate", "dns_cf")`, default still `dns_nsupdate` |
| `dns_nsupdate_server`, `dns_nsupdate_zone` | Required | Optional + Computed, default `""`; required for nsupdate by `ValidateConfig` |
| `dns_cf_token` | | Sensitive, **write-only** |
| `dns_cf_token_version` | | Default `0`; bump to send a new token |
| `dns_cf_token_configured` | | Computed: does OPNsense hold a token? |
| `dns_cf_account_id`, `dns_cf_zone_id` | | Optional, default `""` |

**How write-only secrets work** (the general guide,
[section 3](../guides/terraform-provider-development.md#sensitive-and-write-only)):

- A write-only attribute is sent to the provider during apply and never
  stored, not in plan and not in state. So Terraform can't notice when it
  changes.
- That's what `dns_cf_token_version` is for: change the token and bump the
  number, and the plan shows an update. `Update` then requires the token in
  config, or fails with "dns_cf_token_version changed but no write-only
  dns_cf_token was supplied".
- `dns_cf_token_configured` gives back the one thing worth knowing from the
  live side: whether a token is set at all.

This is biptec's own pattern for `dns_nsupdate_key`, copied for the token.

**How the resource uses it** (`validation_resource.go`):

- **`ValidateConfig`** (new): when `dns_service` is `dns_nsupdate`, or left
  out (the default), the server and zone must be set. That's the check the
  schema's `Required` used to make; now it applies only to nsupdate.
- **Create** requires the secret of the chosen service: `dns_cf_token` for
  `dns_cf`, `dns_nsupdate_key` otherwise.
- **Update** reads the validation first and keeps OPNsense's current secrets
  unless config supplies new ones (`updateSecrets`). Without this, an
  update that didn't mention the token would blank it (the "every field is
  sent" rule), and the next certificate renewal would fail.
- **Import** sets both `_version`s to `0`, so an imported validation with
  no token in config plans no change. That's how the homelab adopts it: the
  token stays where it is, on OPNsense, and never passes through Terraform.
- **`UpgradeState` from 0**: version-0 state (nsupdate only) gets the new
  attributes empty, with token version 0; the following `Read` fills in the
  real account and zone IDs and the `configured` flag. AGENTS.md asks for
  the version bump on any schema change (0004 explains how upgrades run).

**Review:** `updateSecrets` (a regression here would blank the live token);
`validationFromAPI` sets both secrets to null in state.

## 3. `opnsense_acme_action`: four types

```go
var actionTypes = []string{"configd_restart_gui", "configd_restart_haproxy", "configd_restart_nginx", "configd_reload_caddy"}
```

**What.** `type` accepts these four instead of only `configd_restart_gui`.

**Why only four.** os-acme-client has 19 action types, but most need more
settings: an SFTP target, an SSH host and command, appliance credentials
(TrueNAS, Synology, Proxmox…), a generic configd command. The resource
models only `type`, so allowing those would create actions it can't describe
or check for drift. These four need nothing else. Adding another type means
modelling its settings first.

**No version bump here:** only a validator changed, and validators don't
change what's stored in state.

## 4. Tests

| Test | Checks |
|---|---|
| `TestCloudflareTokenIsWriteOnly` | Sensitive, write-only, not computed; schema version 1; the nsupdate fields no longer required |
| `TestDNSServiceAndActionTypeValues` | `dns_cf` accepted, unknown services refused; the four action types accepted, `configd_upload_sftp`/`configd_generic` refused |
| `TestValidationCloudflareConversionKeepsTokenOutOfState` | The token goes out on write; neither secret reaches the state model; `configured` and the version are right |
| `TestUpdateKeepsRemoteSecretsUnlessSupplied` | No token in config → OPNsense's token is sent back; a new one replaces it |
| `TestValidationConfigRequiresNsupdateSettingsOnlyForNsupdate` | `dns_cf` needs no nsupdate settings; nsupdate (explicit or default) needs server and zone |
| `TestValidationUpgradeStateFromV0` | Version-0 state upgrades with its nsupdate fields kept and the Cloudflare ones initialised |
| opnsense-go `TestValidationCloudflareWireContract` | The fields on the wire (section 1) |

**Untested:** writes against a real OPNsense. There's no test VM (the
homelab decided to skip it for now), and the homelab only *imports* these
objects, so nothing is written when it adopts them. The first real write
would be a token rotation; see "After this PR".

## How it was verified

| Check | Result |
|---|---|
| opnsense-go: `make all`, `make check` | Only `validation.go` regenerated; passes |
| `make check` here | Passes |
| `make docs` | `acme_validation.md` and `acme_action.md` updated (the five unrelated pages it also writes are left out, as in 0004) |
| Read-only against the live firewall: a local build through `dev_overrides` and the guard, 7 import blocks, `plan -generate-config-out` | `7 to import, 0 to add, 0 to change`; the generated validation has `dns_service = "dns_cf"` and `dns_cf_token = null # sensitive write-only` |
| The same plan with the generated config | `7 to import, 0 to change` |
| Guard log | 15 GETs and 2 POSTs (`search`, made by hand to list the objects), all 200, nothing blocked; no state written |
| Listing the live objects | Done with secrets masked (only set/empty and lengths printed) |

## After this PR

1. Merge this PR (opnsense-go#2 is merged; the `replace` points at its merge
   commit `c1d0791`, the same tree as the branch commit used while it was
   open), then release `v0.29.45-cjdd.3`.
2. Homelab: import the ACME objects (no token in config), plan 0 changes.
3. Later, rotating the Cloudflare token through Terraform: the token from
   `cloudflare/tokens/` (or SOPS) as an ephemeral input to `dns_cf_token`,
   with `dns_cf_token_version` bumped. That's the first write of this code
   against OPNsense: do it by hand, and check a renewal afterwards.

## Concepts in this PR

- **OPNsense:** one record holding every DNS provider's fields;
  `setBase` updating only the fields it's given; secrets returned on GET.
- **Write-only attributes** and the `_version` companion for rotation.
- **`ValidateConfig`** for checks that depend on another attribute.
- **Why a client struct mirrors only what the provider manages.**
