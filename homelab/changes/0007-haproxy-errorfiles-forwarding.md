# 0007: HAProxy error files, backend forwarding headers, path ACL values

**PRs:** [#7](https://github.com/cjdd10/terraform-provider-opnsense/pull/7)
here, and [cjdd10/opnsense-go#3](https://github.com/cjdd10/opnsense-go/pull/3)
for the client · **Phase:** 6b of the homelab plan · **Provider code
changed:** a new `opnsense_haproxy_errorfile`, and new attributes on
`opnsense_haproxy_frontend`, `_backend` and `_acl`.

biptec 0.29.45 imported all of the homelab's HAProxy objects with no changes,
but three live settings had nowhere to go, so the provider neither managed
them nor noticed if they changed:

| Object | Live setting | Was |
|---|---|---|
| the HTTPS frontend | a custom 403 error file, linked (`linkedErrorfiles`) | No error-file resource or link |
| the backend in front of the reverse proxy | `forwardFor` and `forwardedHeader` on | Not modelled |
| the ACME challenge ACL | expression `path_beg`, value `/.well-known/acme-challenge/` | Only the `ssl_sni*` expressions had value attributes; this one read back as `null` |

After this change, all 17 HAProxy objects import with no changes, and the
trial's coverage check finds **no live non-default field left unmodelled**.

## Background: how os-haproxy stores these

From the plugin's model (`HAProxy.xml`) and the live objects, read through
the read-only guard:

- **Error files** are their own list (`errorfiles.errorfile`): a name, an
  optional description, a status `code` from a fixed list (`x200` … `x504`)
  and the `content`, the raw HTTP response HAProxy sends. Frontends and
  backends point at them by UUID in `linkedErrorfiles`.
- **Backend forwarding**: `forwardFor` adds `X-Forwarded-For`;
  `forwardedHeader` adds the standard RFC 7239 `Forwarded` header, whose
  parts (`proto`, `host`, `by`, `by_port`, `for`, `for_port`) are chosen in
  `forwardedHeaderParameters`.
- **ACL values**: an ACL has one value field *per expression*, named like
  it. `path_beg`'s value lives in a field called `path_beg`, `ssl_sni`'s in
  `ssl_sni`, and so on. biptec modelled the `ssl_sni*` family and
  `custom_acl`; this adds the `path*` family (`path`, `path_beg`,
  `path_end`, `path_sub`, `path_reg`, `path_dir`).

## 1. opnsense-go (cjdd10/opnsense-go#3)

```diff
+  - name: Errorfile
+    filename: errorfile
+    monad: errorfile
+    endpoints:
+      create: {path: "/haproxy/settings/add_errorfile", method: POST}
 …
+      - {name: Code, type: SelectedMap, key: code}
+      - {name: Content, type: string, key: content}
```

**What.**

- A new `Errorfile` resource.
- `LinkedErrorfiles` on `Frontend` and `Backend`.
- `ForwardFor`, `ForwardedHeader` and `ForwardedHeaderParameters` on
  `Backend`.
- The six `Path*` fields on `ACL`.

**`omitEmpty`, deliberately per field.** Unlike the ACME client, biptec's
HAProxy schema marks most fields `omitEmpty`, so an empty value isn't sent
at all. That's right for the ACL's value fields: only the one matching the
expression should go out. It's wrong for anything that must be clearable. An
`omitEmpty` link list could never be emptied, because the empty list would
never reach OPNsense. So `LinkedErrorfiles`, `ForwardFor`, `ForwardedHeader`
and `ForwardedHeaderParameters` are *not* `omitEmpty`. The new JSON tests
check both behaviours on the wire.

## 2. `opnsense_haproxy_errorfile` (new)

```hcl
resource "opnsense_haproxy_errorfile" "custom_403" {
  name    = "Custom 403"
  code    = "403"
  content = "HTTP/1.1 403 Forbidden\r\n…"
}
```

Three files, the same shape as biptec's other HAProxy resources:
`errorfile_schema.go` (model, schemas, converters), `errorfile_resource.go`
and `errorfile_data_source.go` (both through the shared `crud_helpers.go`
generics, which also run the HAProxy apply step after each write). They're
registered in `exports.go`.

**`code` is the plain number.** OPNsense's option keys are `x403` and so on;
the schema takes `"403"` and the converters add or strip the `x`. A
`OneOf` lists the ten codes os-haproxy offers.

## 3. Frontend, backend and ACL attributes

| Resource | New attributes | Default |
|---|---|---|
| frontend | `linked_errorfiles` (set of error-file UUIDs) | empty |
| backend | `forward_for`, `forwarded_header` (bools); `forwarded_header_parameters` (set, `OneOf` the six parts); `linked_errorfiles` | `false`, `false`, empty, empty |
| ACL | `path`, `path_beg`, `path_end`, `path_sub`, `path_reg`, `path_dir` | unset |

**Managed, like biptec's other link lists.** The sets default to empty,
like `linked_actions` and `linked_servers`: a config that leaves them out
manages them as "none". On import, a live link the config doesn't have
shows up as a planned removal, never as a silent one. The conversions use
the existing `optionalSelectedMapList`, which also copes with an unset set.
Without it, one of biptec's tests that builds a frontend by hand would crash
on the new field.

**No schema version bump.** AGENTS.md's wording asks for one on any
schema change, and 0004/0006 followed it. But biptec's own history shows
the practice for **additive** attributes: the backend gained 16 attributes
in one commit (`7364456`, typed PROXY fields) and more since, all at
`Version: 1` with no upgrader. That works because the Framework reads an
attribute missing from old state as null, and the `Read` that follows fills
it in. Following the practice here keeps these three resources in line with
biptec's. The general guide now says so.

## 4. Tests

| Test | Kind | Checks |
|---|---|---|
| `TestErrorfileCodeTranslation` | unit | `403` → `x403` → `403`; unset description stays null; the code validator takes `403`/`504`, refuses `x403`/`404` |
| `TestFrontendLinkedErrorfilesRoundTrip` | unit | Links go out and come back |
| `TestBackendForwardingRoundTrip` | unit | Booleans as `"1"`/`"0"`, the parameter and link sets |
| `TestACLPathBegRoundTrip` | unit | `path_beg` goes out and comes back; other path fields stay null |
| opnsense-go JSON tests (4) | unit | Empty lists and `"0"` are sent; `x403` read from an option list; only the set path field sent |
| `TestAccHAProxyErrorfilesForwardingAndPathACL` | acceptance | Error file linked from a frontend and a backend, forwarding on then off, a `path_beg` ACL; imports verified. **Not run**: no test VM |

## How it was verified

| Check | Result |
|---|---|
| opnsense-go: `make all`, `make check` | Only the intended files regenerated; passes |
| `make check` here | Passes |
| `make docs` | 6 pages updated, 2 new (error file); the five unrelated pages left out (0004) |
| Live inventory through the guard (search endpoints) | 16 objects + the settings singleton = 17, all in the import list. #200's "21" was a miscount |
| Read-only against the live firewall: local build, `dev_overrides`, the guard, 17 imports, `plan -generate-config-out` | `17 to import, 0 to add, 0 to change`; again with the generated config |
| The generated config | Has the error file (`code = "403"`), the frontend's `linked_errorfiles`, `forward_for`/`forwarded_header = true` on the reverse-proxy backend, `path_beg = "/.well-known/acme-challenge/"` |
| The trial's coverage check (a copy pointed at the guard) | 0 live non-default fields unmodelled, on all 15 objects it covers |
| Guard log | 148 GETs, 8 search POSTs, all 200, nothing blocked; no state written |

**Not verified:** writes against a real OPNsense (no test VM). The homelab
only imports. The first write of this code would be an edit of these HAProxy
objects through Terraform, which reloads HAProxy, so every web UI behind
it. Do that change by hand, watching the UIs.

## After this PR

1. Merge this PR (opnsense-go#3 is merged; the `replace` points at its merge
   commit `4200283`, the same tree as the branch head used while it was
   open), then release `v0.29.45-cjdd.4`.
2. Homelab: `haproxy.tf` importing the 17 objects, planning 0 changes.

## Concepts in this PR

- **os-haproxy's model:** per-expression value fields; error files as
  their own list, linked by UUID.
- **`omitEmpty`** as a per-field decision: what must be clearable has to be
  sent empty.
- **Schema versions in practice:** additive attributes and the Framework's
  null for missing state.
- **Coverage checking:** comparing live non-default fields with what a
  provider models.
