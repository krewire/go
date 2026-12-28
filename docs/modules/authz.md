# Package Reference: `auth/authz`

Import: `pkg.krewire.com/go/security/auth/authz` (module `pkg.krewire.com/go/security/auth`)

Contract version: `krewire.authz/v1` (`authz.ContractVersion`, stamped on every decision).

## 1. Purpose

Role gates (`sec.WithRoles`, `web.WithRoles`) answer *who is calling*. `authz` answers *may this verified principal perform this action on this resource, inside this tenant*. It closes the gap between "holds the role `member`" and "may read project `p-42`".

Core owns the mechanism; products own the semantics:

| Core (`authz`) | Product (Dash, Cloud, ...) |
|---|---|
| Request/decision contract, evaluator, deny precedence, fail-closed rules | Resource types, actions and policy rules |
| Tenant isolation and the explicit platform path | Role-to-permission catalog (`Mapper.RolePermissions`) |
| Delegation (agent) ceiling and expiry | Resource facts: owner, assignees, attributes, membership callbacks |
| HTTP, `sec` and `web` adapters, audit-safe decisions | Where decisions are stored and how audits are shipped |

The package depends only on the standard library, `auth` and `model` (guarded by `TestImportBoundary`).

## 2. Contract

- **`Principal`**: `Subject`, `Kind` (`user`, `service`, `agent`), verified `TenantID`, `Roles`, effective `Permissions`, `Platform` (trusted platform-operator authority), optional `Delegation`, `Method`.
- **`Delegation`**: `Delegator`, `Scope []Permission` (ceiling), mandatory `ExpiresAt`.
- **`Resource`**: `Type`, `ID` (empty addresses the collection), owning `TenantID`, and product facts `OwnerID`, `Assignees`, `Attributes` (never copied into decisions).
- **`Request`**: `Principal`, `Action`, `Resource`, optional `ScopeTenant` (can only narrow), `Time` (for delegation expiry; the evaluator never reads the clock).
- **`Permission`**: Krewire Auth format `resource:action`, `resource` (any action), `*`; same matching rules as Auth RBAC (`*` segments, `tools:*` covers `tools:fs`, compound `tools` + `fs:read`). `ParsePermission` rejects empty segments and whitespace.
- **`Decision`**: `Effect`, `Reason`, `Rule`, `Policy` (`name@version`), principal and resource identifiers, `CrossTenant`, `Time`, and a per-rule `Trace`. JSON-safe: no claims, credentials, owners, assignees or attributes.

### Trust sources

Principals come from `Mapper.FromIdentity(auth.Identity)` or from trusted server code via `authz.WithPrincipal` (agent runs, jobs, service calls). The mapper reads only typed, verified fields: `Subject`, `TenantID`, `Roles`, `Method`. `auth.Identity.TenantID` is populated only by `auth.WithUser` (Auth session/userinfo) and by the string `tenant_id` claim of a verified JWT. The untyped `Claims` map, headers, query parameters and bodies are never read. Platform authority is opt-in through `Mapper.PlatformRoles`; with the default empty list, `superadmin` alone never crosses a tenant boundary.

## 3. Evaluation

`authz.New(Policy)` validates and compiles a policy (declared actions and resource types, unique rule IDs, valid effects, parseable permissions, named conditions; cross-tenant only on allow rules). Invalid policies fail at startup with `ErrInvalidPolicy`.

`Evaluator.Evaluate(Request)` is deterministic:

1. Fail-closed prechecks, in order: `no_policy`, `unauthenticated`, `invalid_principal`, `missing_tenant`, `unknown_action`, `unknown_resource`, `incomplete_resource` (no owning tenant), `scope_mismatch`, `delegation_invalid` (agent without delegation, missing delegator, missing or past expiry), `delegation_exceeded`.
2. Rules in declaration order. A rule matches when action and resource type match, the principal has the kind, any of `Roles`, all of `Permissions` (`authz.RequestPermission` means the request's own `type:action`), the tenant check passes, and all conditions hold.
3. **Deny precedence**: the first matching deny rule decides `explicit_deny`, whatever allow rules match.
4. Otherwise the first matching allow rule decides `allowed`.
5. **Default deny**: `cross_tenant` when the resource is in another tenant, else `no_matching_rule`.

Tenant isolation is evaluated independently of roles and permissions: an allow rule matches a foreign-tenant resource only when it is marked `CrossTenant`, the principal is `Platform`, and no delegation is present. Conditions that error or panic never satisfy an allow rule and always satisfy a deny rule. Built-in conditions: `Owner`, `Assigned`, `OwnerOrAssigned` (all evaluated against the delegator under delegation), `Attr(key, value)`, and `Fact(name, fn)` for product callbacks.

## 4. Enforcement

```go
ev, err := authz.New(authz.Policy{
    Name: "dash", Version: "1",
    Actions:   []string{"read", "update"},
    Resources: []string{"project"},
    Rules: []authz.Rule{
        {ID: "member-own", Effect: authz.Allow, Actions: []string{"read", "update"}, Resources: []string{"project"},
            Permissions: []string{authz.RequestPermission}, Conditions: []authz.Condition{authz.OwnerOrAssigned()}},
    },
})
a := &authz.Authorizer{Evaluator: ev, Mapper: authz.Mapper{RolePermissions: catalog}, Audit: ship}

// Service layer, event and WebSocket handlers, jobs: check before reads AND writes.
if err := a.Check(ctx, "update", project.AuthzResource()); err != nil { return err } // errors.Is(err, authz.ErrDenied)

// net/http
mux.Handle("GET /t/{tenant}/projects/{id}", a.Middleware("read", resolveProject, authz.ScopeFromPath("tenant"))(h))

// sec and web stacks: same Authorizer, same decisions.
gates := sec.PolicySet{"project:read": sec.Authorize(a, "read", resolveProject, authz.ScopeFromPath("tenant"))}
g := router.Group("/t/{tenant}", sessionMW, web.Require(web.Authenticated(), web.Authorize(a, "read", resolveWebProject, authz.ScopeFromPath("tenant"))))
```

- **Resolvers** load the resource from the product store by the routed ID; a lookup error denies (`unresolved_resource`). Anonymous callers are denied before the resolver runs. An opaque or hard-to-guess ID is never authorization.
- **HTTP mapping**: allowed passes through; `unauthenticated` is 401; every other denial is 403 with the generic message `access denied`, so callers cannot distinguish "exists in another tenant" from "forbidden". The reason lives in the audit record.
- **WebSocket/event handlers**: authorize each message or event that reads or mutates a resource with `Check`, using the principal bound when the connection was authenticated; do not cache an allow across resources.
- **UI visibility** may call `Decide` to hide actions, but hiding is presentation only; the server-side check is the boundary.
- **Web routes**: matched `{param}` values are available to route-level middleware through `http.Request.PathValue`.

## 5. Audit

`Authorizer.Audit` receives every decision, allow and deny. `Decision.Record()` drops the trace for compact events; `Decision.Evidence()` projects the decision onto `model.VerificationEvidence` (`GateTypeSecurity`, `PASSED` for allow, `BLOCKED` for deny, SHA-256 evidence hash) so authorization outcomes can join a `model.VerificationLedger`. Delegated decisions carry both the actor (`Subject`, `Kind`) and `OnBehalfOf`; cross-tenant platform decisions carry `CrossTenant` and `Platform`.

## 6. Compatibility and migration

- `sec.Require`, `sec.Authenticated`, `sec.WithRoles`, `sec.PolicySet` and their `web` counterparts are unchanged and remain the route-level gates. Add `sec.Authorize` / `web.Authorize` next to them; a role gate passing never substitutes for the resource decision.
- `auth.Identity` gains the additive `TenantID` field; `Claims["tenant_id"]` is still populated for existing readers, but new code must use the typed field.
- Migration path: replace handler-local role checks such as `id.HasRole("org_admin")` guarding a resource with a policy rule plus `Check`/`Authorize`; keep role gates for coarse route access.
- Pre-1.0: breaking changes to the request/decision semantics bump `ContractVersion`.

## 7. Consumer integration notes

### Krewire Auth ([auth#23](https://github.com/krewire/auth/issues/23))

- Core consumes Auth's principal through `auth.User` (userinfo) → `auth.WithUser` → `auth.Identity{Subject, TenantID, Roles, Method}`. Auth must keep `sub`, `tenant_id` and `roles` server-derived; core trusts exactly these.
- Permission strings and matching are mirrored from `auth/rbac` (`Permission.Matches`); any change to the shared format must land in both places (`TestPermissionMatchesAuthSemantics` pins the core side). Core's parser is stricter (malformed grants are rejected rather than coerced).
- Core does not infer platform authority from `superadmin`. When Auth defines a distinguishable platform claim (auth#23 §1, "tenant-bound vs platform-bound"), consumers map it with `Mapper.PlatformRoles` or set `Principal.Platform` from that verified claim. Until then, products opt in explicitly.
- If Auth starts returning resolved permissions in userinfo, extend the mapping into `Principal.Permissions`; the evaluator needs no change.
- Account status (suspended/pending) and revocation stay Auth concerns: a session that fails verification yields no identity, which authz denies as `unauthenticated` (covered by `TestStaleSessionDenied`). Note the Auth client cache (`WithCacheTTL`, default 30s) bounds revocation latency.

### Krewire Dash ([dash#27](https://github.com/krewire/dash/issues/27))

- Dash owns one `authz.Policy` (its permission catalog and matrix) and one `Mapper` (`superadmin`, `org_admin`, `member` → Dash permissions). Keep both centralized; handlers call `Check` or use `sec/web.Authorize`, never `HasRole`.
- Guest is the anonymous principal: public routes do not invoke authz; every private route does and returns 401.
- Superadmin cross-tenant support access: set `PlatformRoles: []string{"superadmin"}` and mark only the intended allow rules `CrossTenant` (for example read-only support paths); exclude secret-bearing resource types from those rules, and audit via `Decision.CrossTenant`.
- Admin delegation limits and role-grant escalation belong to Auth's grant API; Dash still authorizes the "assign role" action as a resource operation (`members:update` in the tenant).
- Agents and terminal tools: run with `authz.WithPrincipal(ctx, Principal{Kind: authz.KindAgent, Delegation: &authz.Delegation{Delegator: user, Scope: ..., ExpiresAt: ...}})`; destructive operations get explicit deny rules for `KindAgent` or require an approval fact via `authz.Fact`.
- Verification scenarios 1-8 of krewire/krewire#830 are covered generically in `auth/authz` and `web/authorize_test.go`; Dash should repeat them with its real catalog.

### Commerce store roles ([krewire#849](https://github.com/krewire/krewire/issues/849))

- `commerce/storeaccess` (removed from this repository) was the first in-core consumer: its role × resource × action matrix compiles to an `authz.Policy`, its `Guard` rebuilds the per-store principal from the live membership on every request, and support access is the only `CrossTenant` rule, reachable only by a `Platform` principal holding an explicit, time-boxed, audited `SupportGrant`.
- Agents receive an `authz.Delegation` whose scope is the delegator's live store role, so the evaluator's delegation ceiling enforces "never more than the human who delegated".
