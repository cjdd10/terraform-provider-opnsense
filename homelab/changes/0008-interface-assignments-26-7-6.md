# 0008: Interface assignments on OPNsense 26.7.6+: read, import, refuse writes

**PRs:** [#8](https://github.com/cjdd10/terraform-provider-opnsense/pull/8)
here, and [cjdd10/opnsense-go#4](https://github.com/cjdd10/opnsense-go/pull/4)
for the client · **Phase:** 6c of the homelab plan · **Provider code
changed:** `opnsense_interfaces_assignment` (and its data source).

`opnsense_interfaces_assignment` couldn't even read an assignment on
OPNsense 26.7.9:

```
json: cannot unmarshal object into Go struct field Assignment.dhcprejectfrom of type string
```

After this change it reads and imports all of them, with no changes
planned. But on 26.7.6 and later it **refuses every create, update and
delete, at plan time**, because its writes have never been tested against
that API, and a wrong write on `wan` or `lan` can cut the firewall off.
That was a deliberate choice for the homelab (option 1 of three).

## Background: two shapes of one API

The read-only trial found more than one wrong field type. Comparing
upstream OPNsense's model across releases
(`src/opnsense/mvc/app/models/OPNsense/Interfaces/NetworkInterface.xml`):

| Release | Model | |
|---|---|---|
| 26.7.1–26.7.5 | 27–29 lines | barely any assignment API |
| 26.7.6–26.7.10 | 244 lines | the full model |

biptec wrote its client on 2026-07-28, before 26.7.6, with names that
match no upstream release (`type`, a separate `subnet`). It was most likely
written against biptec's own patched 26.7.1 image, the private one its CI
boots ([0003](0003-actions-registration.md)). Upstream's shape differs in
three ways:

| | biptec's shape | upstream 26.7.6+ |
|---|---|---|
| IPv4 type | `type`: `none`, `static`, `dhcp` | `type4`: `""`, `staticv4`, `dhcp`, `pppoe`… |
| Addresses | `ipaddr` + `subnet` (and v6) | `ipaddr` as CIDR, `192.0.2.1/24`; no `subnet` |
| Six fields | strings | option lists: `gateway`, `gatewayv6`, `track6-interface`, `dhcprejectfrom` (a list), `dhcp6-ia-pd-len`, `dhcp6vlanprio` |

There's also `dhcp6-ia-pd-len`, which stores a **code**, not a length:
`0` = /64, `1` = /63, … `16` = /48.

## 1. opnsense-go: read both (cjdd10/opnsense-go#4)

```diff
-    type: string
-    key: dhcprejectfrom
+    type: SelectedMapList
+    key: dhcprejectfrom
 …
+  - name: IPv4Type4
+    type: SelectedMap
+    key: type4
+    omitEmpty: true
```

- **The six fields become `SelectedMap`/`SelectedMapList`.** These types
  already accept a plain string as well as an option list (see their
  `UnmarshalJSON`), and marshal to the same string. So the older shape
  still parses, and nothing changes on the wire.
- **`type4` is added next to `type`**, as AGENTS.md asks for renamed
  fields ("keep both keys"). It's `omitEmpty`, so an API without it never
  receives it.
- `subnet`/`subnetv6` stay, for the older shape.

## 2. The provider: read both shapes

In `assignment_schema.go`, the read converters now:

- take `type4` when set, else `type`, and map `staticv4`/`staticv6` →
  `static`, empty → `none`; other values (`pppoe`…) pass through;
- split a CIDR address into `address` and `prefix` when there's no separate
  prefix;
- read option lists by their selected key, dropping OPNsense's empty
  "nothing selected" entry (`dhcprejectfrom` reads as `[""]` otherwise);
- read `ia_pd_length` from a code as `64 − code`; a value already in 48–64
  is a length and passes through (the ranges don't overlap). The schema
  has always meant a prefix length: its validator is 48–64;
- read `track6-prefix-id` in hexadecimal too (`0x0`).

The write converters only follow the new client types. They still send the
older shape, and on 26.7.6+ they're never reached (section 3).

## 3. Refusing writes on 26.7.6+ (`assignment_version_guard.go`)

```go
var assignmentUpstreamAPIVersion = [3]int{26, 7, 6}
```

**What.** If a plan would create, change or destroy an assignment, the
provider reads OPNsense's version (`core/firmware/info`,
`product_version`, e.g. `26.7.9_3`). On 26.7.6 or later it fails the
**plan** with *"Interface Assignment Writes Not Supported on This
OPNsense"*, saying to make the change in the UI and then align the config.
The same check runs again in `Create`, `Update` and `Delete`.

**How it works.**

- `ModifyPlan` runs during planning for every resource. A plan that
  changes nothing (an import, a refresh) has `Plan.Raw` equal to
  `State.Raw`, and passes without even asking for the version.
- Anything else triggers the check. So a homelab PR that would touch an
  interface **fails in CI before anyone can merge it**, rather than halfway
  through an apply.
- It **fails closed**: if the version can't be read or parsed, writes are
  refused too.
- biptec's own image reports 26.7.1, so its CI keeps writing as before.

**Also moved:** the check that a new assignment can't use an identifier
OPNsense reserves (`lan`, `wan`, `optN`). It used to be a schema
validator, which runs on all config. That made it refuse a config that
imports the existing `lan` and `wan`. It's now in `ModifyPlan`, for creates
only. The old validator type is removed (staticcheck flagged it unused).

biptec's other guards stay as they were: `allow_readdress` for device or
address changes and for deletes.

## 4. Lifting the refusal: what a test VM would give

The refusal is there because the homelab decided to skip phase 5's test VM
for now. To lift it:

1. **A test VM** running the firewall's release (26.7.x), with the four
   NICs biptec's acceptance tests expect: management `lan` on an isolated
   bridge, `wan`, and two spares. The design is in the homelab's notes:
   VMID 910, an isolated management bridge plus a second NIC on ops-fedora,
   `wan` on the home network for downloads, spares disconnected.
2. **Send the 26.7.6+ shape** on create and update: `type4`, CIDR
   `ipaddr`, and `ia_pd_length` back to a code.
3. **Run `assignment_acceptance_test.go`** (biptec's: creates, updates,
   readdressing with `allow_readdress`, import, deletes) against the VM,
   plus a test that changes only a description on an imported assignment.
4. **Raise `assignmentUpstreamAPIVersion`**, or remove the guard, once
   they pass.

The same VM would cover the other untested write paths: the ACME token
rotation (0006) and HAProxy edits (0007).

## 5. Tests

| Test | Checks |
|---|---|
| `TestAssignmentWriteRefusalByVersion` | 26.7.6, 26.7.9_3, 26.7.10, 27.1 and unreadable versions refused; 26.7.5, 26.7.1, 26.1.4 allowed; the message names the version and the UI |
| `TestAssignmentModeMapping` | `staticv4`/`staticv6` → `static`, empty → `none`, the `type` fallback, `pppoe` passes through |
| `TestAssignmentAddressAndPDLength` | CIDR split; the older address/prefix pair; ia-pd codes 0/8/16 → 64/56/48, lengths unchanged, `none` → null; empty list entries dropped |
| `TestAssignmentReadsUpstreamShape` | A 26.7.6+-shaped assignment reads into the same model as before |
| opnsense-go (3) | The 26.7.6+ response parses; the older strings still parse; empty `type4` not sent |
| biptec's existing interface tests | Still pass |

## How it was verified

| Check | Result |
|---|---|
| opnsense-go: `make all`, `make check` | Only `assignment.go` regenerated; passes |
| `make check` here | Passes |
| Read-only against the live firewall (26.7.9_3): local build, `dev_overrides`, the guard, the 4 assignments imported | `4 to import, 0 to add, 0 to change`, also with the generated config |
| The generated `lan` | `ipv4 = { mode = "static", address = "<the LAN address>", prefix = 24 }`, `ipv6 = { mode = "track6", track_interface = "wan", ia_pd_length = 64 }`: the live values |
| The same plan with one description changed | **Refused at plan time**: *Interface Assignment Writes Not Supported on This OPNsense … OPNsense 26.7.9_3 uses the upstream interface assignment API* |
| Guard log | GETs only, nothing blocked; no state written |

## What was deliberately left out

- **Writing the 26.7.6+ shape.** Without a test it would be guesswork on the
  riskiest resource. Section 4 is the path.
- **The 27 fields upstream added** (offloading, DHCP options, 6rd, …) and
  that the resource doesn't model. On the homelab's interfaces they're at
  their defaults, and with writes refused they can't be blanked.

## Concepts in this PR

- **Two shapes of one API**, read side by side; "keep both keys".
- **`ModifyPlan` as a safety gate:** failing a plan before anything is
  written, and failing closed.
- **Option lists that mean "nothing"** (the selected empty key), and codes
  versus values (`dhcp6-ia-pd-len`).
