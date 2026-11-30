# Developing this provider

How this OPNsense provider is built and how to change it, in this fork. It
assumes the concepts in
[terraform-provider-development.md](terraform-provider-development.md)
(schemas, CRUD, import, acceptance tests). The rules for the fork itself
(branches, versions, releases) are in [HOMELAB.md](../../HOMELAB.md), and
biptec's code conventions, which apply in full, are in
[AGENTS.md](../../AGENTS.md) (and `opnsense-go`'s own `AGENTS.md`).

## 1. Two repos, three layers

```
HCL ──▶ terraform-provider-opnsense          (this repo)
          internal/service/<service>/          schema, model, CRUD, conversions
             │  typed Go structs and methods: Unbound().AddHostOverride(ctx, obj)
             ▼
        opnsense-go                          (github.com/cjdd10/opnsense-go)
          pkg/<service>/                       generated from schema/<service>.yml
          pkg/api/                             HTTP, auth, retries, write mutex, reconfigure
             │  HTTPS + basic auth (API key:secret)
             ▼
        OPNsense REST API                    /api/<module>/<controller>/<command>
```

- **opnsense-go** knows the API: URLs, JSON field names, response shapes.
  It has no idea Terraform exists.
- **The provider** knows Terraform: schemas, plans, state. It converts
  between Terraform values and opnsense-go's structs and calls its methods.

A fix can sit in either layer. Rule of thumb: if the JSON doesn't parse or
an endpoint is wrong, it's opnsense-go. If the attribute is missing, its
validation is too narrow or its default causes diffs, it's the provider.
New fields often need both.

### Module paths stay biptec's

Both repos still declare `module github.com/biptec/...` in `go.mod`, and
every import in the code says `github.com/biptec/...`. The provider's
`go.mod` has:

```
replace github.com/biptec/opnsense-go => github.com/cjdd10/opnsense-go v0.0.0-<date>-<commit>
```

which tells Go: "wherever the code imports biptec's client, fetch the
source from our fork at this commit". Renaming the module paths would touch
hundreds of files and conflict with every sync from biptec, so we don't.

## 2. The OPNsense API in five minutes

OPNsense's newer pages ("MVC" models) all expose the same API shape:

| Call | Method | Example | Returns |
|---|---|---|---|
| search | `GET`/`POST` | `/api/unbound/settings/searchHostOverride` | `{"rows": [...], "total": N}` |
| get | `GET` | `/api/unbound/settings/getHostOverride/<uuid>` | `{"host": {…fields…}}` |
| add | `POST` | `/api/unbound/settings/addHostOverride` | `{"result": "saved", "uuid": "…"}` |
| set | `POST` | `/api/unbound/settings/setHostOverride/<uuid>` | `{"result": "saved"}` |
| del | `POST` | `/api/unbound/settings/delHostOverride/<uuid>` | `{"result": "deleted"}` |
| reconfigure | `POST` | `/api/unbound/service/reconfigure` | applies the saved config to the running service |

Things that look odd at first:

- **The "monad".** Bodies are wrapped in one key named after the model
  item: `{"host": {"hostname": "x", …}}`. opnsense-go wraps and unwraps it
  (the `monad:` field in the schema YAML).
- **Saving isn't applying.** `add`/`set` write `config.xml`; nothing
  changes on the box until `reconfigure` runs. opnsense-go calls reconfigure
  after every write, under a global mutex so two writes don't interleave with
  a reconfigure.
- **Booleans are `"0"`/`"1"` strings; unset numbers are `""`.**
- **Option lists.** A field with choices comes back as every option with a
  `selected` flag:

  ```json
  "type": {
    "A":    {"value": "A (IPv4 address)", "selected": 1},
    "AAAA": {"value": "AAAA (IPv6 address)", "selected": 0}
  }
  ```

  but you send just the key (`"type": "A"`). opnsense-go's `api.SelectedMap`
  (one choice), `api.SelectedMapList` (several, comma-separated) and
  `api.SelectedMapListNL` (several, newline-separated) hide this.
- **The endpoint can decide a field.** Some controllers overlay values on
  what you send: Unbound's `addForward`/`setForward` always store
  `type=forward` and `addDot`/`setDot` always `type=dot`, whatever the body
  says (`__call` routes `…Dot` to `…Forward` and `addBase`'s third argument
  overrides the field). Then the client needs one endpoint pair per value,
  and the provider has to pick it ([0004](../changes/0004-unbound-forward-type.md)).
  Check the controller, not just the model XML, when a field seems ignored.
- **Updates only touch the fields you send.** `set…` (`setBase`) writes the
  fields in the request and keeps the rest. But opnsense-go sends *every*
  field its struct has, so a field the client knows and the provider doesn't
  set goes out empty and is blanked. Add a field to the client only together
  with the provider code that sets it ([0006](../changes/0006-acme-cloudflare.md)).
- **Secrets come back in clear text** on `get` (API tokens, keys). Model them
  write-only, never copy them into state, and keep the live value on update
  unless a new one is supplied (`updateSecrets` in `acmeclient`).
- **Validation errors** come back as `{"result": "failed", "validations":
  {"host.hostname": "message"}}` with HTTP 200, not as an HTTP error.
- **Settings pages** (singletons) have just `get` and `set` with no UUID,
  e.g. `/api/haproxy/settings/get`.

### Finding out what an endpoint does

1. **The model XML in OPNsense's source** is the truth: every field, its
   type, default and allowed values. Core:
   `opnsense/core` → `src/opnsense/mvc/app/models/OPNsense/<Module>/<Model>.xml`.
   Plugins (HAProxy, ACME): `opnsense/plugins` → `net/haproxy/…`,
   `security/acme-client/…`. The controllers next to them
   (`…/controllers/OPNsense/<Module>/Api/*Controller.php`) give the URLs.
2. **The browser's network tab** on the OPNsense UI page: the UI uses this
   same API, so you see the exact calls and bodies.
3. **A live GET** (read-only) through the guard proxy, see
   [section 6](#6-trying-a-build-against-the-real-firewall-read-only).

## 3. opnsense-go: the client is generated

Don't hand-write client code. Each service is described in
`schema/<service>.yml`, and `make all` generates `pkg/<service>/*.go`.
A resource looks like this (abridged from `schema/acmeclient.yml`):

```yaml
- name: Validation
  filename: validation
  monad: validation
  endpoints:
    create:  { path: /acmeclient/validations/add,    method: POST }
    read:    { path: /acmeclient/validations/get,    method: GET }
    update:  { path: /acmeclient/validations/update, method: POST }
    delete:  { path: /acmeclient/validations/del,    method: POST }
    search:  { path: /acmeclient/validations/search, method: POST }
  attrs:
  - { name: Enabled,    type: string,      key: enabled }
  - { name: Method,     type: SelectedMap, key: method }
  - { name: DNSService, type: SelectedMap, key: dns_service }
```

From it the generator writes a `Validation` struct with JSON tags and
`AddValidation`, `GetValidation`, `UpdateValidation` and `DeleteValidation`
methods on the `acmeclient` controller. So:

- **New field:** add an `attrs` entry, `make all`, commit the generated
  files with it. CI's `make-generate-check` fails if you forget.
- **Wrong type:** change the `type:`. A worked example is the homelab trial's
  interface-assignment failure:

  ```
  json: cannot unmarshal object into Go struct field Assignment.dhcprejectfrom of type string
  ```

  `schema/interfaces.yml` declares `dhcprejectfrom` as `type: string`, but
  OPNsense 26.7 returns it as an option list (an object). The fix is to
  declare it with the matching `SelectedMap…` type after checking the model
  XML, regenerate, and add a unit test that parses a real 26.7 response.
- **Renamed field across OPNsense versions:** keep both keys (AGENTS.md →
  "Renamed API fields").
- **Never edit a file marked `// Code generated … DO NOT EDIT.`**

## 4. The provider: one package per OPNsense module

```
internal/
├── provider/provider.go        provider schema, Configure (builds the API client), lists every service
├── service/<service>/
│   ├── exports.go              Resources() and DataSources() for the service
│   ├── <thing>_schema.go       model struct, schema, convert…SchemaToStruct / convert…StructToSchema
│   ├── <thing>_resource.go     Metadata, Schema, Configure, CRUD, ImportState
│   ├── <thing>_data_source.go
│   └── <thing>_resource_test.go   acceptance tests
├── tools/type_utils.go         the "0"/"1" and "" conversions
├── validators/                 custom validators (IP, CIDR, UUID, "required when"…)
└── acctest/                    the acceptance-test harness (provider factories, pre-checks)
```

### Reading a resource, using `unbound/host_override` as the example

1. **`host_override_schema.go`**:
   - `hostOverrideResourceModel`: one `types.X` field per attribute, with
     `tfsdk` tags;
   - `hostOverrideResourceSchema()`: the attributes;
   - `convertHostOverrideSchemaToStruct`: model → `unbound.HostOverride`
     (Terraform values → API strings, using `tools.BoolToString`,
     `api.SelectedMap(...)`, `tools.Int64ToStringNegative`);
   - `convertHostOverrideStructToSchema`: the reverse, used by `Read` and
     import.

   Most bugs live in these two converters, and they're pure functions, so
   unit-test them.
2. **`host_override_resource.go`**: CRUD in the standard shape. Notice:
   - `Create` reads the object back after `Add`, so state holds the values
     OPNsense actually stored (defaults filled in, normalised);
   - `Read` turns `*errs.NotFoundError` into `resp.State.RemoveResource`;
   - `ImportState` is the one-line passthrough of the UUID.
3. **`exports.go`** registers the constructor, and `provider.go` collects
   every service.

Newer services (`haproxy`, `bind`, `caddy`) share a generic
`crud_helpers.go` that wires the add/get/update/delete functions and the
apply step once, instead of repeating them in every resource. Prefer it when
adding to those services.

### Conventions worth knowing (from AGENTS.md)

- New resources start with `Version: 1` in the schema. Changing an
  existing schema shape means a version bump and an `UpgradeState`.
- `id` is `Computed` with `UseStateForUnknown()`.
- Numbers use `-1` for "unset" (because the API's `""` has no int64 form).
- `MarkdownDescription` comes from the OPNsense UI's help text; optional
  attributes end with "Defaults to `x`.". Run `make docs` after schema
  changes and commit `docs/`.
- Singletons (settings pages) are import-only: `Create` explains the import
  ID, `Delete` only forgets the state.
- A resource never deletes objects it didn't create.

## 5. Making a change, end to end

Say a new field needs both repos (the common case):

1. **opnsense-go**, on a topic branch off `homelab`:
   - edit `schema/<service>.yml`, run `mise exec -- make all`;
   - add or adjust a unit test with a real API response;
   - `mise exec -- make check`.
2. **Provider, wired to the local client while developing:**
   `go mod edit -replace github.com/biptec/opnsense-go=../opnsense-go`
   (a local path; **never commit this form**).
3. **Provider code:** model field, schema attribute, both converters, a unit
   test for the converters, then `make docs`.
4. **Acceptance test** against the test VM (never the homelab firewall):

   ```sh
   export OPNSENSE_URI=https://<test-vm> OPNSENSE_API_KEY=… OPNSENSE_API_SECRET=… OPNSENSE_ALLOW_INSECURE=true
   mise exec -- make testacc PKG=acmeclient TEST=TestAccACMEValidation
   ```

   Extend the existing test with the new attribute in a create step and an
   update step; the import step and the post-apply empty plan come for free.
5. **Pull requests:** opnsense-go first. Once it's merged into `homelab`,
   point the provider at it for real:

   ```sh
   go mod edit -replace github.com/biptec/opnsense-go=github.com/cjdd10/opnsense-go@homelab
   go mod tidy
   ```

   Then the provider PR, with its explanation in `homelab/changes/`.
6. **Release** (the owner), then the homelab repo bumps the pinned version.

## 6. Trying a build against the real firewall, read-only

Before importing anything into the homelab's state, check the build against
the live config without writing to it. This is the method the original
trials used:

1. Build and point `dev_overrides` at it (see the general guide, section 7).
2. Run a **read-only guard proxy** in front of the OPNsense API. It forwards
   `GET` (and `POST` to `search…` endpoints, which only read) and refuses
   everything else with 403. Point the provider's `uri` at the proxy. Even a
   bug that tries to write can't. The proxy lives with the homelab tooling,
   not in this public repo.
3. In a scratch root with local state, write `import` blocks for the live
   objects and run `tofu plan -generate-config-out=generated.tf`. Read
   errors show up here.
4. Run `tofu plan` again with the generated config: it should be
   `N to import, 0 to change`. Any change is a default or normalisation bug.
5. Compare the live fields that differ from OPNsense's defaults with what
   the schema models. Unmodelled fields with real values are gaps: the
   provider would neither manage them nor show drift on them.

## 7. Pitfalls seen so far

The first five are from the homelab's read-only trial of biptec 0.29.45;
the rest from setting up releases, the registry and Actions
([0002](../changes/0002-registry.md), [0003](../changes/0003-actions-registration.md)).

| Symptom | Cause | Layer |
|---|---|---|
| Import fails: `Attribute dns_service value must be one of: ["dns_nsupdate"], got: "dns_cf"` | A `OneOf` validator narrower than what OPNsense accepts | Provider |
| Import fails: `type must be one of: ["configd_restart_gui"]` for an ACME action | The same | Provider |
| Read fails: `cannot unmarshal object into … dhcprejectfrom of type string` | The client declares an option list as a string | opnsense-go |
| Plan shows `+ "IPv4"` on 8 aliases | Provider default `["IPv4"]` where OPNsense stores nothing | Provider (or the user's config) |
| Plan is clean but an ACL's match value imports as `null` | The value field isn't modelled for that expression | Provider |
| `dist/` has no `…_manifest.json` after a goreleaser run | goreleaser only uploads it to the release (`release.extra_files`); take it from the release, or copy `terraform-registry-manifest.json` | Release |
| The lock file has 4 `zh:` hashes for 3 platforms | Expected: one per line of the signed `SHA256SUMS`, the manifest included | Release |
| `/.well-known/terraform.json` is 404 on GitHub Pages | Jekyll (on by default) drops dot-folders; `gh-pages` needs a `.nojekyll` file | Registry |
| `tofu providers lock` after a version bump: *locked provider … does not match configured version constraint* | It never moves an already-locked provider; remove its block (or the lock file) first, or `tofu init -upgrade` ([0005](../changes/0005-registry-followups.md)) | Consumer |
| After changing a provider's `source`, `init` still installs the old one | The state still names it; `tofu state replace-provider <old> <new>` rewrites it | Consumer |
| Two exports of the same GPG secret key differ byte for byte | gpg re-encrypts the key with a fresh salt on every export; export once and use that copy everywhere | Release |
| A workflow input could inject shell code | `${{ inputs.x }}` inside `run:` is pasted into the script before the shell runs; pass it through `env:` | CI |
| `gh workflow disable x.yml` answers 404 although the file is there | GitHub only registers a workflow once an event triggers it or a push to the default branch changes it; disable it after its first run ([0003](../changes/0003-actions-registration.md)) | CI |
| A link list can't be emptied through Terraform | The client field is `omitEmpty`, so the empty list is never sent; lists and flags that must be clearable can't be `omitEmpty` ([0007](../changes/0007-haproxy-errorfiles-forwarding.md)) | opnsense-go |
| A setting set in the UI is blanked by a Terraform update | The client struct has the field but the provider never sets it, so it's sent empty; add client fields only with the provider code that sets them ([0006](../changes/0006-acme-cloudflare.md)) | opnsense-go / Provider |
| A resource can't read the live box at all | It was written against biptec's own OPNsense image, not upstream's API (interface assignments: `type`/`subnet` versus upstream 26.7.6's `type4`/CIDR); compare the model XML across release tags ([0008](../changes/0008-interface-assignments-26-7-6.md)) | opnsense-go / Provider |
| A number reads back wrong (`0` where 48-64 is expected) | The field stores a code, not the value (`dhcp6-ia-pd-len`: 0 = /64 … 16 = /48); read the model's `OptionValues` | Provider |
| A field you send is ignored, and the stored value always comes out the same | The controller overlays it from the endpoint (Unbound's forward `type`); use the endpoint for the value you want ([0004](../changes/0004-unbound-forward-type.md)) | opnsense-go |
| A `push: tags` workflow doesn't run for a release's tag | The tag was created through the API with `GITHUB_TOKEN`, and events caused by that token never start workflows (only `workflow_dispatch` and `repository_dispatch` are exempt) | CI |

## 8. Tests in this fork

- `mise exec -- make test` (unit, no OPNsense): run it on every change.
- `mise exec -- make check`: format, unit tests, vet, staticcheck, the
  Python script tests (biptec's `scripts/` and this fork's
  `homelab/registry/`). The `quality.yml` workflow runs the same.
- Acceptance tests: only against the OPNsense test VM. Use `-p 1` (the
  Makefile does): the tests share one instance. **There's no test VM yet**
  (the homelab decided to skip it for now), so this fork's write paths are
  covered by unit and fake-server tests only, and the riskiest ones are
  refused instead: interface assignments on OPNsense 26.7.6+. A test VM
  would let them be tested and the refusal lifted; what it needs is in
  [0008](../changes/0008-interface-assignments-26-7-6.md#4-lifting-the-refusal-what-a-test-vm-would-give).
- biptec's CI also assigns every service package to a test shard
  (`terraform-test-reusable.yml`). That workflow is off in this fork, but
  keep the assignment when adding a package, so a change stays easy to send
  upstream.
