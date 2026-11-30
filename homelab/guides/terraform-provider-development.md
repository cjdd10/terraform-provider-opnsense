# Terraform/OpenTofu provider development

A general guide to how providers work and how they're built, written for
someone who uses Terraform or OpenTofu daily but hasn't written a provider.
Nothing here is specific to OPNsense; for that, see
[developing-this-provider.md](developing-this-provider.md). Examples use this
repo's code where it helps.

"Terraform" below means Terraform or OpenTofu: OpenTofu is a fork of
Terraform 1.5 and speaks the same plugin protocol, so providers work with
both. Where they differ, it's said.

## 1. What a provider is

A provider is a separate program. Terraform core (the `tofu` binary) knows
nothing about OPNsense, AWS or anything else: it reads HCL, builds a
dependency graph, keeps state and works out plans. Everything that touches a
real API happens in a provider.

When you run `tofu plan`, core:

1. installs the provider binary (`tofu init`, from a registry or a mirror,
   into `.terraform/providers/`);
2. starts it as a **child process**;
3. talks to it over **gRPC** on a local socket, using the **plugin protocol**
   (version 5 or 6; this provider uses 6). The handshake comes from
   HashiCorp's `go-plugin` library: the provider prints a line with the
   socket address to stdout, and core connects to it;
4. sends it requests ("here's your config", "read this resource", "plan this
   change", "apply it") and gets typed answers back;
5. stops it when done.

So a provider is a gRPC server that answers a fixed set of calls. You almost
never write that server by hand: a Go library implements the protocol, and
you implement interfaces.

### The SDK and the Framework

There are two Go libraries for this:

| | `terraform-plugin-sdk/v2` (SDKv2) | `terraform-plugin-framework` (the Framework) |
|---|---|---|
| Age | The original (2019), still very common | The current one; what HashiCorp recommends for new providers |
| Protocol | 5 | 6 (or 5) |
| Types | Go primitives through `schema.ResourceData` getters; null and "not set" are hard to tell apart | `types.String`, `types.Bool`… with explicit null and unknown states |
| Features | Limited nested attributes, no write-only or ephemeral support | Nested attributes, plan modifiers, validators, write-only attributes, ephemeral resources, functions |

This provider uses **the Framework**, and everything below assumes it.

## 2. What happens during a plan and an apply

Knowing which provider method runs when explains most provider bugs. Here's
`tofu apply` for one resource:

```
tofu apply
│
├─ GetProviderSchema        → Schema() of the provider and every resource
├─ ValidateProviderConfig   → provider-level validators
├─ ValidateResourceConfig   → attribute validators (OneOf, regex…) and ConfigValidators
├─ ConfigureProvider        → provider Configure(): build the API client
│                             (it's handed to each resource's Configure())
├─ UpgradeResourceState     → UpgradeState(), if the stored schema version is older
├─ ReadResource (refresh)   → Read(): what does the real object look like now?
├─ PlanResourceChange       → Defaults, plan modifiers, ModifyPlan(): the proposed new state
│    (the plan is shown; you say yes)
├─ PlanResourceChange again → the plan is recomputed and must match
└─ ApplyResourceChange      → Create(), Update() or Delete()
```

`tofu plan` stops after the first `PlanResourceChange`. `tofu import` (or an
`import` block) calls `ImportResourceState` → your `ImportState()`, then
`Read()`.

In the Framework, each of those calls maps to a Go method on your resource
type:

| Method | Interface | Job |
|---|---|---|
| `Metadata` | `resource.Resource` | The type name: `opnsense_unbound_host_override` |
| `Schema` | `resource.Resource` | Declares the attributes |
| `Configure` | `resource.ResourceWithConfigure` | Receives the API client from the provider |
| `Create` / `Read` / `Update` / `Delete` | `resource.Resource` | The CRUD calls |
| `ImportState` | `resource.ResourceWithImportState` | Turns an import ID into an initial state |
| `UpgradeState` | `resource.ResourceWithUpgradeState` | Migrates state written by an older schema version |
| `ModifyPlan` | `resource.ResourceWithModifyPlan` | Custom plan logic beyond plan modifiers |
| `ConfigValidators` | `resource.ResourceWithConfigValidators` | Checks across attributes ("A requires B") |

A Go idiom you'll see at the top of every resource file:

```go
var _ resource.Resource = &hostOverrideResource{}
var _ resource.ResourceWithImportState = &hostOverrideResource{}
```

These lines do nothing at run time. They make the compiler check that the
type implements those interfaces, so a typo in a method signature fails the
build instead of silently dropping a feature.

## 3. Schemas

The schema is the contract between the user's HCL and your code: which
attributes exist, their types, which are required, and how they behave in a
plan.

```go
"enabled": schema.BoolAttribute{
    MarkdownDescription: "Enable the override for this host. Defaults to `true`.",
    Optional:            true,
    Computed:            true,
    Default:             booldefault.StaticBool(true),
},
```

### Required, Optional, Computed

| Flags | Meaning | Example |
|---|---|---|
| `Required` | The user must set it | `hostname` |
| `Optional` | The user may set it; if not, it's null | `description` |
| `Computed` | Only the provider sets it | `id` |
| `Optional` + `Computed` | The user may set it; if not, the provider fills it in | `enabled` with a default, or a value the API picks |

A `Default` needs `Optional` + `Computed`: the default is what goes in the
plan when the user leaves the attribute out.

**Defaults are where drift is born.** If the provider's default differs from
what the API stores when the field is left empty, every plan shows a change.
A real case from this homelab's trial: biptec's `opnsense_firewall_alias`
defaults `ip_protocol` to `["IPv4"]`, but OPNsense stores an empty value for
port aliases, so 8 aliases showed `+ "IPv4"` until the config said
`ip_protocol = []`.

### Types

| Schema type | Model field | HCL |
|---|---|---|
| `StringAttribute` | `types.String` | `"x"` |
| `BoolAttribute` | `types.Bool` | `true` |
| `Int64Attribute` | `types.Int64` | `42` |
| `ListAttribute{ElementType: types.StringType}` | `types.List` | `["a", "b"]` (ordered) |
| `SetAttribute{ElementType: ...}` | `types.Set` | `["a", "b"]` (unordered, no duplicates) |
| `MapAttribute` | `types.Map` | `{ k = "v" }` |
| `SingleNestedAttribute` / `ListNestedAttribute` | `types.Object` / `types.List` of objects | `x = { … }` / `x = [{ … }]` |

**List or set?** If the API doesn't keep order (or sorts), use a set,
otherwise the user's order and the API's order fight and every plan shows a
reordering. If order matters (rule order, for instance), use a list and make
sure the API keeps it.

### Null, unknown and known

Every Framework value has three states, which is why the model uses
`types.String` and not `string`:

- **null**: not set (`types.StringNull()`).
- **unknown**: will be known after apply, shown as `(known after apply)`
  (`types.StringUnknown()`). An `id` is unknown when you plan a create.
- **known**: a real value (`types.StringValue("x")`).

Read with `.ValueString()`, `.IsNull()` and `.IsUnknown()`. An unknown value
must never reach the end of `Create`/`Update`: every computed attribute has
to be known by then, or core reports "provider returned an unknown value
after apply".

### Validators and plan modifiers

- **Validators** reject bad config before any API call:
  `stringvalidator.OneOf("A", "AAAA", "MX")`, length limits, regexes, and
  custom ones (this repo has `internal/validators/`). Make them too narrow
  and you block real configurations: biptec's ACME validation only allowed
  `dns_service = "dns_nsupdate"`, so importing a Cloudflare (`dns_cf`)
  validation failed at this step.
- **Plan modifiers** change the proposed value during planning:
  - `stringplanmodifier.UseStateForUnknown()`: keep the old value instead of
    showing `(known after apply)`. Used on `id`, which never changes after
    create.
  - `stringplanmodifier.RequiresReplace()`: changing this attribute destroys
    and recreates the resource. Only for fields the API can't update in place.

### Sensitive and write-only

- `Sensitive: true` hides the value in plan output. **It's still stored in
  state in clear text** (OpenTofu can encrypt the whole state, as this
  homelab does).
- `WriteOnly: true` (newer; supported by the OpenTofu version this homelab
  pins): the value is sent to the provider on apply but **never stored in
  plan or state**. Ideal for API tokens the remote side never returns anyway.
  The catch: since there's no stored value, Terraform can't see when it
  changes. The usual pattern is a companion `..._version` number the user
  bumps to rotate the secret (biptec's ACME `dns_nsupdate_key` +
  `dns_nsupdate_key_version` do exactly that).

## 4. The model and the CRUD contract

The schema says what attributes exist; the **model** is the Go struct they're
read into:

```go
type hostOverrideResourceModel struct {
    Enabled  types.Bool   `tfsdk:"enabled"`
    Hostname types.String `tfsdk:"hostname"`
    Id       types.String `tfsdk:"id"`
}
```

The `tfsdk` tags must match the schema's attribute names exactly, or reading
the plan into the struct fails at run time.

Each CRUD method follows the same shape:

```go
func (r *X) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
    var data xModel
    resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)   // 1. plan → model
    if resp.Diagnostics.HasError() { return }

    apiObj := convertModelToAPI(&data)                       // 2. model → API struct
    id, err := r.client.AddX(ctx, apiObj)                    // 3. call the API
    if err != nil {
        resp.Diagnostics.AddError("Client Error", err.Error())
        return
    }
    data.Id = types.StringValue(id)                          // 4. fill computed values
    resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)  // 5. model → state
}
```

The rules core enforces, and which most provider bugs break:

1. **After `Create`/`Update`, state must match the plan** for every
   attribute the user set. If the API normalises a value (lowercases a
   hostname, sorts a list, trims a space) and you store the normalised
   value, core fails with *"Provider produced inconsistent result after
   apply"*. If you store the planned value instead, the next `Read` shows
   the normalised one and you get a permanent diff. The fix is in the
   schema: a set instead of a list, a validator that only accepts the
   normalised form, or a custom type that treats both as equal.
2. **`Read` must report reality**, not echo state. That's what makes drift
   visible: someone changes something in the UI, `Read` returns the new
   value, the plan shows the difference.
3. **`Read` must remove a resource that no longer exists**
   (`resp.State.RemoveResource(ctx)`) instead of returning an error. Then
   the next plan offers to recreate it. An error here would break every plan
   until someone runs `tofu state rm` by hand.
4. **`Delete` must tolerate the object already being gone.**
5. **Anything the provider doesn't model is invisible.** If the API object
   has 40 fields and the schema 10, the other 30 are neither managed nor
   checked for drift. Usually fine, but know which ones matter (the
   homelab's HAProxy trial found three).

### Diagnostics

Errors and warnings go into `resp.Diagnostics` (`AddError`,
`AddWarning`, `AddAttributeError` for one attribute), not into a returned
`error`. Several can accumulate; core shows them all. Check
`resp.Diagnostics.HasError()` after each step that can fail and return
early.

## 5. Import

Import adopts an object that already exists. The user gives an ID (usually
the remote UUID):

```hcl
import {
  to = opnsense_unbound_host_override.forgejo
  id = "1f0e…"
}
```

`ImportState` puts that ID in state, usually with one line:

```go
resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
```

then core calls `Read`, which fills in everything else. That's why `Read`
must be able to rebuild every attribute from the API alone, with no help
from prior state. For singletons (a settings page that always exists) the ID
is a fixed string, such as `"wireguard_settings"`, and `Create` usually just
tells you to import instead.

`tofu plan -generate-config-out=generated.tf` with `import` blocks writes the
HCL for you from what `Read` returned. It's how this homelab's trials
checked biptec against the live firewall without writing anything.

## 6. Schema versions and state upgrades

State is stored as JSON shaped by the schema at the time. If you rename an
attribute, change its type or restructure it, old state no longer fits. So:

1. bump `Version` in the schema (this repo starts every resource at
   `Version: 1`);
2. implement `UpgradeState()`, returning one upgrader per old version, which
   reads the old shape and writes the new one.

Adding a new optional attribute doesn't strictly need an upgrade: missing
attributes read as null. This repo's AGENTS.md asks for a version bump and
an upgrader for *any* schema change, but biptec's own history doesn't bump
for purely additive attributes (the HAProxy backend gained 16 at once in
`7364456`, still `Version: 1`). Here: bump when an attribute changes type,
shape or meaning, or when old state needs translating; for additions,
follow the resource's history ([0007](../changes/0007-haproxy-errorfiles-forwarding.md);
0004 and 0006 bumped anyway, which is harmless).

How an upgrade runs: OpenTofu sees the stored `schema_version` is older and
sends the old JSON to `UpgradeResourceState` before anything else. The
Framework decodes it with the upgrader's `PriorSchema`, **silently dropping
attributes that schema doesn't have**, and the upgrader returns the new shape.
Then `Read` runs as usual. So an attribute an upgrader can't compute can stay
null, and `Read` fills it in from the API. Dropping unknown attributes also
lets state written by another provider with extra attributes upgrade cleanly
(browningluke's `type` in [0004](../changes/0004-unbound-forward-type.md)).
Keep each prior schema frozen in code: only its attribute types matter.

## 7. Logging and debugging

- `tflog.Debug(ctx, "message", map[string]any{"id": id})` logs from provider
  code. It only shows with `TF_LOG=DEBUG` (everything) or
  `TF_LOG_PROVIDER=DEBUG` (providers only), plus `TF_LOG_PATH=file.log` to
  write to a file. **Debug logs can contain secrets**: never paste them
  without checking.
- **`dev_overrides`** run your local build without releasing it. In a CLI
  config file (`~/.tofurc`, or a file named by `TF_CLI_CONFIG_FILE`):

  ```hcl
  provider_installation {
    dev_overrides {
      "registry.kaientai.xyz/cjdd/opnsense" = "/home/you/go/bin"
    }
    direct {}
  }
  ```

  `tofu plan` then uses the binary in that folder, with a warning. Skip
  `tofu init` for that provider: overrides bypass installation and the lock
  file.
- **A debugger:** if `main.go` has a `-debug` flag (this one does), start
  the provider with it under `dlv` (Delve); it prints a
  `TF_REATTACH_PROVIDERS=…` line. Export that, run `tofu plan` in another
  terminal, and core uses the running process, so breakpoints hit.

## 8. Testing

### Unit tests

Plain `go test`. They suit the pure functions: model↔API conversions,
validators, parsers. Fast, no network. In this repo `go test ./...` must pass
with no OPNsense around.

### Acceptance tests

The real test of a provider. `terraform-plugin-testing` runs actual
`terraform`/`tofu` commands against a real API with your provider built in:

```go
resource.Test(t, resource.TestCase{
    PreCheck:                 func() { acctest.AccPreCheck(t) },   // env vars set?
    ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,     // the provider under test
    Steps: []resource.TestStep{
        {   // 1. create, then check attributes
            Config: `resource "opnsense_x" "test" { name = "a" }`,
            Check:  resource.TestCheckResourceAttr("opnsense_x.test", "name", "a"),
        },
        {   // 2. import it and compare with the state from step 1
            ResourceName: "opnsense_x.test", ImportState: true, ImportStateVerify: true,
        },
        {   // 3. update in place
            Config: `resource "opnsense_x" "test" { name = "b" }`,
            Check:  resource.TestCheckResourceAttr("opnsense_x.test", "name", "b"),
        },
    },  // after the last step, everything is destroyed
})
```

After every step the framework also runs a plan and **fails if it isn't
empty**. That catches most normalisation and default bugs automatically. The
import step catches attributes `Read` can't rebuild.

They only run with `TF_ACC=1`, because they **create and delete real
objects**. Hence a throwaway test instance, never production. To run them
with OpenTofu instead of Terraform, point `TF_ACC_TERRAFORM_PATH` at the
`tofu` binary (see the `terraform-plugin-testing` docs for the
provider-address variables that go with it).

## 9. Documentation

Registry docs are generated by `tfplugindocs` from each attribute's
`MarkdownDescription`, the templates in `templates/` and the examples in
`examples/`. Write descriptions as user documentation: they're what people
read on the registry.

## 10. Releasing and installing

### The release files

The Terraform tooling expects exact names (goreleaser does this):

```
terraform-provider-opnsense_0.29.45-cjdd.1_linux_amd64.zip      # binary inside
terraform-provider-opnsense_0.29.45-cjdd.1_SHA256SUMS            # sha256 of every zip
terraform-provider-opnsense_0.29.45-cjdd.1_SHA256SUMS.sig        # detached GPG signature
terraform-provider-opnsense_0.29.45-cjdd.1_manifest.json         # plugin protocol versions
```

The binary inside is `terraform-provider-<name>_v<version>`.

### How `tofu init` finds a provider

The source address `registry.kaientai.xyz/cjdd/opnsense` is
`<hostname>/<namespace>/<type>`. With no hostname,
`registry.opentofu.org` is assumed. For a registry host, `tofu init`:

1. fetches `https://<hostname>/.well-known/terraform.json` (service
   discovery), which gives the base URL for `providers.v1`;
2. `GET <base>/<namespace>/<type>/versions`: the versions and their platforms;
3. `GET <base>/<namespace>/<type>/<version>/download/<os>/<arch>`: the zip's
   URL, the `SHA256SUMS` and signature URLs, and the GPG public key;
4. downloads the zip, checks it against `SHA256SUMS`, and checks
   `SHA256SUMS` against the signature and key. **OpenTofu requires a valid
   signature from any registry except `registry.opentofu.org`.**

All of these are GET requests for fixed paths, so a registry can be static
files, which is how this fork's registry on GitHub Pages works
([homelab/registry/](../registry/README.md) has the files and an example
download response). OpenTofu doesn't look at the `Content-Type` of the
`versions` and `download` responses, so extensionless files are fine. The
other install methods (network mirror, filesystem mirror, `dev_overrides`)
are configured in the CLI config file's `provider_installation` block.

### What `tofu init` verifies

The checks, and what each one stops (each row was tried against this fork's
registry, [change 0002](../changes/0002-registry.md#how-it-was-verified)):

| Check | Stops |
|---|---|
| The registry's `shasum` equals the zip's line in `SHA256SUMS` | Release assets swapped without touching the registry |
| The signature over `SHA256SUMS` is valid for a key in `signing_keys` | Anyone without the private key: a re-signed, edited, corrupted or missing signature |
| The downloaded zip's SHA-256 equals its line | A zip replaced after signing |
| The lock file's hashes (once there is one) | Anything different from what was installed first, whatever the signature says |

So the trust chain is: key → signature → `SHA256SUMS` → zip. The key
itself comes from the registry, so the registry is trusted the first time;
the lock file pins everything after that.

### Testing a registry without DNS

A `host` block in a CLI config file (`TF_CLI_CONFIG_FILE=…`) replaces service
discovery for one hostname:

```hcl
host "registry.kaientai.xyz" {
  services = {
    "providers.v1" = "https://localhost:8443/v1/providers/"
  }
}
```

`tofu init` then fetches that host's providers from the given URL, so a
registry can be tried locally under its real address, before DNS points at
it. It must be HTTPS; a throwaway CA is trusted through `SSL_CERT_FILE`
(Go's TLS on Linux reads it).

### The lock file

`.terraform.lock.hcl` records, per provider, the version and hashes:

- `zh:` hashes are the zips' SHA-256, as listed in `SHA256SUMS`; the
  registry provides them for **every platform**. OpenTofu records one for
  every line of the signed `SHA256SUMS`, so a three-platform release gives
  four (the manifest's hash too): expected, not a stray;
- `h1:` hashes are of the unpacked contents, computed locally for the
  platforms actually installed.

A lock file made on one machine has to work on the others (ops-fedora is
`linux_amd64`, the CI runner `linux_arm64`, the Mac `darwin_arm64`). After
changing provider or version, `tofu providers lock -platform=…` for each
platform fills in all the hashes. It won't **move** a provider that's
already locked to a new version, though ("locked provider … does not match
configured version constraint"): remove that provider's block from the lock
file first (or the whole file, if it's the only one), or run
`tofu init -upgrade` before `providers lock`.

`tofu init` and `tofu plan` also install every provider the **state** names,
not only the configuration's. So after changing a provider's source, the old
one keeps being installed until `tofu state replace-provider` rewrites the
state.

### Versions

Semantic versioning: `MAJOR.MINOR.PATCH`, with breaking changes in a major
bump (below 1.0, by convention, in a minor bump). A pre-release such as
`0.29.45-cjdd.1` is only picked by an exact constraint (`= 0.29.45-cjdd.1`):
`~> 0.29` never matches a pre-release.

## Further reading

- Plugin Framework docs: <https://developer.hashicorp.com/terraform/plugin/framework>
  (resources, schemas, plan modification, acceptance testing).
- `terraform-plugin-testing`: <https://developer.hashicorp.com/terraform/plugin/testing>
- OpenTofu's provider registry and network mirror protocols:
  <https://opentofu.org/docs/internals/provider-registry-protocol/>
- Debugging providers: <https://developer.hashicorp.com/terraform/plugin/debugging>
- A small, readable Framework provider to compare against:
  `hashicorp/terraform-provider-scaffolding-framework` on GitHub.
