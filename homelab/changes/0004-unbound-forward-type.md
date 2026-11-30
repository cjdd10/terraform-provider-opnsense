# 0004: `type` on `opnsense_unbound_forward` (query or DNS-over-TLS)

**PRs:** [#4](https://github.com/cjdd10/terraform-provider-opnsense/pull/4)
here, and [cjdd10/opnsense-go#1](https://github.com/cjdd10/opnsense-go/pull/1)
for the client · **Phase:** 6d of the homelab plan · **Provider code
changed:** yes, one resource and its data source.

`opnsense_unbound_forward` gets back the `type` attribute that upstream
(browningluke/opnsense) has and biptec's fork lost: `query` for a plain
query forward, `dot` for DNS-over-TLS. Writes go to the OPNsense endpoint
that matches the type. This is a port of upstream's fix
(`88efdfb`, "opnsense_unbound_forward always created a DoT entry", their
#169) onto biptec's code, plus the state upgrade biptec's conventions ask
for.

## Background: what was actually wrong

Before this change, the fork's resource had no `type`, and opnsense-go's
`Forward` only knew OPNsense's `addDot`/`getDot`/`setDot`/`delDot`
endpoints. In OPNsense's `Unbound/Api/SettingsController.php`:

```php
private $type = 'forward';

public function __call($method, $args)
{
    // addDot, setDot… don't exist: route them to addForward, setForward…
    $fn = preg_replace('/Dot/', 'Forward', $method);
    if (method_exists(get_class($this), $fn) && preg_match("/.*dot/i", $method)) {
        $this->type = "dot";
        …
public function addForwardAction()
{
    return $this->addBase('dot', 'dots.dot', [ "type" => $this->type ]);
}
```

Both kinds of entry live in one list (`dots.dot`), and the **endpoint**
decides the stored `type`: `addBase`'s third argument overrides whatever
the request body said. So:

- every entry the fork created or updated became DoT, and a plain query
  forward couldn't be made at all;
- the homelab's 4 Cloudflare DoT forwarders were never at risk from the
  missing attribute. An earlier homelab note ("an update might turn them
  into plain forwarders") was too cautious and is corrected in the homelab
  PR that adopts this release.

`getForward` and `delForward` don't look at the type (`getBase` and
`delBase` with no filter), so reading or deleting works for either kind
through either endpoint.

## 1. opnsense-go: `Forward` and `Dot` (cjdd10/opnsense-go#1)

```diff
   - name: Forward
     filename: forward
     monad: dot
     endpoints:
       create:
-        path: "/unbound/settings/addDot"
+        path: "/unbound/settings/addForward"
 …
+  - name: Dot
+    filename: dot
+    monad: dot
+    endpoints:
+      create:
+        path: "/unbound/settings/addDot"
 …
```

**What.** In `schema/unbound.yml`, `Forward` moves to the `…Forward`
endpoints, and a new `Dot` resource takes the `…Dot` ones. Same fields, same
monad (`dot`, the JSON wrapper key). `make all` regenerated
`pkg/unbound/forward.go` (4 paths) and wrote `pkg/unbound/dot.go`, which
gives `AddDot`, `GetDot`, `UpdateDot` and `DeleteDot`.

**Why this shape.** It's exactly upstream browningluke/opnsense-go's split.
If biptec ever ports upstream's fix, theirs and ours will look the same, which
keeps syncs simple. The alternative, keeping `Forward` on the DoT endpoints
and adding a `QueryForward`, would have kept old callers' behaviour but
diverged from both upstreams for good.

**How code generation works here** (the provider guide,
[section 3](../guides/developing-this-provider.md#3-opnsense-go-the-client-is-generated)):
the YAML is the source of truth, `make all` runs `go generate` per package,
and every generated file says `DO NOT EDIT`. Never hand-edit `forward.go` or
`dot.go`.

**Behaviour change for callers:** `AddForward`/`UpdateForward` now make query
forwards. The only caller is this provider, which switches to `AddDot`/
`UpdateDot` for DoT in the same change.

**Review:** the YAML block comment, and that the generated diff is only the
4 paths plus the new file.

## 2. `go.mod`: the client with that change

```diff
-replace github.com/biptec/opnsense-go => github.com/cjdd10/opnsense-go v0.0.0-20261120223100-a512b599bb1a
+replace github.com/biptec/opnsense-go => github.com/cjdd10/opnsense-go v0.0.0-20261130105258-bd745d3253a2
```

`bd745d3` is the merge of opnsense-go#1 into its `homelab` branch (0001
explains pseudo-versions). While that PR was open, this one pointed at its
branch commit `bb98d93`. After the merge it moved here with
`go mod edit -replace github.com/biptec/opnsense-go=github.com/cjdd10/opnsense-go@homelab && go mod tidy`,
so the provider never depends on a commit that only exists on a deleted
branch. Both commits have the same tree; `go.sum`'s `h1:` line still
changes, because Go hashes the module zip and the zip's paths include the
version.

## 3. `forward_schema.go`: the attribute, the translation, version 1

```go
"type": schema.StringAttribute{
    MarkdownDescription: "Type of forward. Available values: `query`, `dot` (DNS-over-TLS). Defaults to `query`.",
    Optional:            true,
    Computed:            true,
    Default:             stringdefault.StaticString("query"),
    Validators: []validator.String{stringvalidator.OneOf("query", "dot")},
},
```

**What.**

- `type` on the resource (Optional + Computed with a default, see the
  general guide's [table](../guides/terraform-provider-development.md#required-optional-computed))
  and on the data source (Computed).
- `forwardTypeToAPI`/`forwardTypeFromAPI`: the schema says `query` where
  OPNsense says `forward`, as upstream does (`type = "forward"` on a forward
  resource reads oddly). These two functions are the only translation.
- `Version: 1`, and a frozen `forwardResourceSchemaV0` plus
  `forwardResourceModelV0` for the upgrade (section 4).

**The default, `query`, is a deliberate choice.** It's upstream's, so
configs written for upstream mean the same thing here. The cost is that a
config without `type` now plans `dot → query` for an existing DoT entry,
and applying that would turn it into a plain forwarder. That's why the
homelab's forwarders get `type = "dot"` back in the same PR that bumps the
version, and why that PR's plan must show no changes. A default of `dot`
would have kept biptec's behaviour silently, but made the attribute's
meaning differ from upstream's forever.

**How reading works.** OPNsense returns `type` as an option list
(`{"forward": {"selected": 0}, "dot": {"selected": 1}}`); opnsense-go's
`SelectedMap` keeps the selected key, and `forwardTypeFromAPI` turns it into
`query` or `dot`.

## 4. `forward_resource.go`: write to the right endpoint, upgrade old state

```go
func (r *forwardResource) addForward(ctx context.Context, forward *unbound.Forward) (string, error) {
    if forward.Type.String() == "dot" {
        return r.client.Unbound().AddDot(ctx, forwardToDot(forward))
    }
    return r.client.Unbound().AddForward(ctx, forward)
}
```

**Routing.** `Create` and `Update` call `addForward`/`updateForward`, which
pick the endpoint pair from the type. `Read` and `Delete` are unchanged
(`GetForward`/`DeleteForward` work for both kinds).

**State upgrade.** biptec's AGENTS.md: any schema change bumps `Version`
and adds `UpgradeState`. Here is how it runs, from first principles:

1. State stores each resource's attributes as JSON plus the
   `schema_version` it was written with.
2. When the provider's schema version is higher, OpenTofu sends the old
   JSON to `UpgradeResourceState` before anything else.
3. The framework decodes it with the upgrader's `PriorSchema` (our frozen
   V0), **ignoring any attribute V0 doesn't have**
   (`IgnoreUndefinedAttributes`, in the framework's `fwserver`). The
   upgrader copies every field and leaves `type` null.
4. The `Read` that follows sets `type` from OPNsense.

Step 3 matters for the homelab: its forwarders' state was written by
browningluke/opnsense 0.26, which *has* `type` and is also version 0. That
extra key is dropped on the way in, then re-read from OPNsense. A test
covers exactly this, through the provider's real protocol server.

Strictly, the framework would have coped without a version bump: a missing
attribute reads as null. The bump is there because the convention says so,
and because it makes the change visible in state (`schema_version: 1`).

**Review:** `forwardToDot` copies every field; the upgrader carries
`id`, `enabled`, `domain`, `server_ip`, `server_port` and `verify_cn`.

## 5. Tests

| Test | Kind | Checks |
|---|---|---|
| `TestForwardTypeTranslation` | unit | `query` ↔ `forward`, `dot` ↔ `dot` |
| `TestConvertForwardType` | unit | Both converters, both types |
| `TestForwardTypeFromOptionList` | unit | A real option-list response reads as `dot` |
| `TestForwardWritesUseTypeSpecificEndpoints` | unit, wire level | Through the real opnsense-go client against a fake OPNsense (`httptest`): `query` → `addForward`/`setForward`, `dot` → `addDot`/`setDot`. It fails if the routing is removed (checked by removing it once) |
| `TestForwardUpgradeStateFromV0` | unit | The upgrader alone: fields kept, `type` null, schema version 1 |
| `TestUnboundForwardUpgradeStateFromBrowninglukeV0` | unit, protocol level | browningluke-shaped state with `"type":"dot"`, through `UpgradeResourceState` on the provider server: no diagnostics, `type` null, fields kept |
| `TestAccUnboundForwardResource*` | acceptance | Upstream's additions: `type` checked in the basic and DoT tests, the DoT config sets `type = "dot"`, and a new `_TypeChange` test goes query → dot → query in place |

The acceptance tests **haven't run**: they need the OPNsense test VM (phase
5), which doesn't exist yet. The write path against a real OPNsense is
therefore covered only by the wire-level test above and by OPNsense's source.

## 6. Docs

`make docs` regenerated `docs/resources/unbound_forward.md` and
`docs/data-sources/unbound_forward.md` (the new `type` line). The resource's
example already had `type = "dot"`, left over from upstream; it's valid
again.

## How it was verified

| Check | Result |
|---|---|
| opnsense-go: `make all`, then `make check` | Only the intended files changed; format, tests, vet and staticcheck pass |
| `make check` here | Passes (format, all unit tests including the 6 new ones, vet, staticcheck, the Python tests) |
| `make docs` | The two forward pages updated (five unrelated pages it also writes are left out, below) |
| Read-only against the live firewall: a local build through `dev_overrides`, the 4 Cloudflare forwarders imported through the read-only guard | With `type = "dot"`: `4 to import, 0 to change`, and the import reads `type = "dot"`. Without `type`: `~ type = "dot" -> "query"` on each, so forgetting it is loud in a plan |
| Guard log | 8 GETs, nothing blocked; local state, none written |

## What was deliberately left out

- **Running the acceptance tests**: no test VM yet (phase 5).
- **Five doc pages `make docs` writes for other resources**
  (`core_hasync_sync`, `interface_policy_assignment`,
  `interface_sync_policy` ×2, `routing_apply`): biptec's `docs/` lacks them
  on `main` too. They're biptec's to add; committing them here would only
  mean sync conflicts. CI's generate check compares tracked files only, so
  it isn't affected.
- **A search-based data source by type**: not needed.

## After this PR

1. Merge this PR (opnsense-go#1 is merged and the `replace` points at it).
2. Release `v0.29.45-cjdd.2`.
3. Homelab PR: the pin to `= 0.29.45-cjdd.2`, `type = "dot"` back on the 4
   forwarders, a new lock file, and the too-cautious notes corrected. Its
   plan must show no changes.

## Concepts in this PR

- **OPNsense:** an endpoint can decide a stored value, whatever the body
  says (here `type`, through `__call` and `addBase`'s overlay).
- **opnsense-go:** schema YAML → generated code; one model, two endpoint
  pairs.
- **Framework:** `Default` with Optional + Computed; validators; schema
  versions, `UpgradeState` with a frozen prior schema; how unknown
  attributes in old state are dropped.
- **Testing:** fake-server (`httptest`) tests through the real client;
  calling the provider's protocol server directly; checking that a test can
  fail.
