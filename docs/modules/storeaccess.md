# Package Reference: `commerce/storeaccess`

Import: `github.com/krewire/krewire/commerce/storeaccess` (module `github.com/krewire/krewire/commerce`)

Contract version: `krewire.commerce.storeaccess/v1` (`storeaccess.ContractVersion`, stamped on every audit event). Tracking issue: [krewire#849](https://github.com/krewire/krewire/issues/849) (EPIC #833).

## 1. Two-level role model

| Level | Roles | Source of truth | Scope |
|---|---|---|---|
| Platform | `SUPERADMIN` → Auth `superadmin`; `ADMIN` (support staff) → Auth `support_admin` | Auth `platform_roles` claim, mapped by `authz.Mapper.PlatformRoles` onto `Principal.Platform` | Platform operations; **no implicit store access** |
| Merchant account | `MEMBER` → the account's tenant role in Auth `roles` (one merchant = one Auth tenant) | Auth tenant role grants ([auth#23](https://github.com/krewire/auth/issues/23)) | May create stores in its tenant (product decision) |
| Store staff | `owner`, `manager`, `cs`, `content_editor`, `finance_viewer` | `storeaccess.Membership` records (product data) | One store |
| Break-glass | `support` | `storeaccess.SupportGrant` | One store, read-only, time-boxed |

Store roles are not Auth claims: Auth tells the product *who* the caller is and which tenant it belongs to; the store membership tells *what* it may do in one store, and it is read on every request.

## 2. Access matrix (single source of truth)

`storeaccess.Matrix` (role × resource × action) and `storeaccess.AgentDenied` are data. They are compiled into a core [`auth/authz`](authz.md) policy (`storeaccess.Policy`, ID `commerce.store@<MatrixVersion>`), rendered below, and expanded into the tests (`TestMatrixGeneratedHumanSuite`, `TestMatrixGeneratedAgentSuite`). `TestMatrixDocIsCurrent` fails when this table drifts; regenerate with `STOREACCESS_UPDATE_DOC=1 go test ./storeaccess -run TestMatrixDocIsCurrent` from `commerce/`.

Permissions use the Krewire Auth format `resource:action` (`orders:update`); `Role.PermissionStrings` returns them for registering store roles with Auth `rbac` or showing them in UIs.

<!-- BEGIN GENERATED STORE MATRIX -->
Matrix version `2026-12-11.1`, generated from `storeaccess.Matrix` and `storeaccess.AgentDenied`.

| Resource | Action | owner | manager | cs | content_editor | finance_viewer | support | agent |
|---|---|---|---|---|---|---|---|---|
| `orders` | `list` | Y | Y | Y | - | Y | Y | Delegated |
| `orders` | `read` | Y | Y | Y | - | Y | Y | Delegated |
| `orders` | `create` | Y | Y | - | - | - | - | Delegated |
| `orders` | `update` | Y | Y | Y | - | - | - | Delegated |
| `orders` | `delete` | Y | Y | - | - | - | - | Never |
| `orders` | `export` | Y | Y | - | - | - | - | Never |
| `products` | `list` | Y | Y | Y | Y | - | Y | Delegated |
| `products` | `read` | Y | Y | Y | Y | - | Y | Delegated |
| `products` | `create` | Y | Y | - | Y | - | - | Delegated |
| `products` | `update` | Y | Y | - | Y | - | - | Delegated |
| `products` | `delete` | Y | Y | - | Y | - | - | Never |
| `products` | `export` | Y | Y | - | - | - | - | Never |
| `pages` | `list` | Y | Y | - | Y | - | Y | Delegated |
| `pages` | `read` | Y | Y | - | Y | - | Y | Delegated |
| `pages` | `create` | Y | Y | - | Y | - | - | Delegated |
| `pages` | `update` | Y | Y | - | Y | - | - | Delegated |
| `pages` | `delete` | Y | Y | - | Y | - | - | Never |
| `pages` | `export` | Y | Y | - | - | - | - | Never |
| `customers` | `list` | Y | Y | Y | - | - | Y | Delegated |
| `customers` | `read` | Y | Y | Y | - | - | Y | Delegated |
| `customers` | `create` | Y | Y | - | - | - | - | Delegated |
| `customers` | `update` | Y | Y | Y | - | - | - | Delegated |
| `customers` | `delete` | Y | Y | - | - | - | - | Never |
| `customers` | `export` | Y | Y | - | - | - | - | Never |
| `finance` | `list` | Y | Y | - | - | Y | Y | Delegated |
| `finance` | `read` | Y | Y | - | - | Y | Y | Delegated |
| `finance` | `create` | Y | - | - | - | - | - | Delegated |
| `finance` | `update` | Y | - | - | - | - | - | Delegated |
| `finance` | `delete` | Y | - | - | - | - | - | Never |
| `finance` | `export` | Y | Y | - | - | Y | - | Never |
| `settings` | `list` | Y | Y | - | - | - | Y | Delegated |
| `settings` | `read` | Y | Y | - | - | - | Y | Delegated |
| `settings` | `create` | Y | - | - | - | - | - | Never |
| `settings` | `update` | Y | Y | - | - | - | - | Never |
| `settings` | `delete` | Y | - | - | - | - | - | Never |
| `settings` | `export` | Y | - | - | - | - | - | Never |
| `staff` | `list` | Y | Y | - | - | - | Y | Delegated |
| `staff` | `read` | Y | Y | - | - | - | Y | Delegated |
| `staff` | `create` | Y | Y | - | - | - | - | Never |
| `staff` | `update` | Y | Y | - | - | - | - | Never |
| `staff` | `delete` | Y | Y | - | - | - | - | Never |
| `staff` | `export` | Y | - | - | - | - | - | Never |
<!-- END GENERATED STORE MATRIX -->

`support` is never granted by membership. `agent` cells are a ceiling: an agent also needs its own store role and its delegator's live role to allow the action.

## 3. Membership model and invitation contract

`Membership{StoreID, TenantID, UserID, Kind (user|agent), Role, Status (invited|active), InvitedBy, DelegatedBy, ExpiresAt, CreatedAt, UpdatedAt}`. Only `active` confers access. Removal deletes the record.

`Service` (all operations audited, escalation-checked and applied atomically per store through `MembershipStore.Mutate`):

| Operation | Who | Rules |
|---|---|---|
| `Found(actor, store)` | the merchant creating the store | first membership only; actor's tenant must own the store; actor becomes `owner` |
| `Invite(actor, store, userID, userTenant, role)` | `staff:create` | invitee must be an Auth account of the store's tenant; actor's role must cover `role`; invitation expires (`InviteTTL`, 7 days) |
| `Accept(actor, store)` | the invitee | pending, unexpired invitation of the caller |
| `ChangeRole(actor, store, target, role, reason)` | `staff:update` | actor covers target's current and new role; no self-change; last active owner never demoted |
| `Remove(actor, store, target, reason)` | `staff:delete`, or the delegator of the target agent | actor covers target's role; removes the target's agents too; last active owner never removed |
| `Leave(actor, store)` | any member | last active owner cannot leave |
| `Delegate(actor, store, agentID, role, ttl, reason)` | any active human member | role covered by actor's role, never `owner`, `ttl ≤ MaxAgentTTL` (30 days) |
| `OpenSupport` / `CloseSupport` | platform operator | see §5 |

"Covers" means every permission of the other role is in the actor's role, so only owners promote to, demote from or remove owners, and staff can never grant above themselves. The actor's role is re-checked inside the atomic mutation. Invitation delivery (mail, links) is the product's concern; the contract is the membership state machine above.

## 4. Enforcement contract (shared with [#830](authz.md))

- Every store request goes through `Guard.Decide`/`Check` with the **record's** store (`Target{Store, Type, ID}`), and the route store asserted with `InStore(routeStore)`. A record of store B addressed under store A's route is denied.
- **List endpoints** call `Guard.ListScope(p, resourceType, store)` and build the query only from the returned `Scope` (`WHERE store_id = ? AND tenant_id = ?`); `Filter` drops foreign rows as defense in depth. A single-record check never authorizes a list.
- The store principal is rebuilt from the live membership on every call; the caller's Auth roles and permissions do not apply to store data. Nothing is cached, so removal or demotion takes effect on the next request (Auth's userinfo cache, default 30 s, only bounds *identity* revocation).
- HTTP: `Decision.HTTPStatus()` gives 200, 401 (unauthenticated), **404** when the caller has no access path to the store (no membership, other tenant, other route store), 403 otherwise.
- `MembershipStore.Mutate` must be atomic per store (SQL: lock the store's membership rows) so the last-owner invariant holds across replicas; `MemoryStore` is the reference implementation.

## 5. Break-glass support access

A platform principal (`Principal.Platform`, from `platform_roles` only; a tenant role string named `superadmin` is not enough) has **no** store access until `Service.OpenSupport(operator, store, reason, ttl)` issues a `SupportGrant`: reason required (≤ 500 chars, no control characters), `0 < ttl ≤ MaxSupportTTL` (4 hours), human only, audited before it is stored. While active, the operator acts as `support` (read/list only) in that one store, through a `CrossTenant` allow rule; every decision on that path emits a `store.support.access` event and is denied if the event cannot be written. `CloseSupport` revokes early.

## 6. Agents

Agents hold store roles through the same membership model (`Kind: agent`, `DelegatedBy`, mandatory `ExpiresAt`). At runtime the Guard builds an `authz.Delegation` whose scope is the delegator's **live** role, so an agent never holds more than the human who delegated to it: demoting the delegator narrows the agent and removing the delegator revokes it on the next request. A caller-supplied `Principal.Delegation` can only narrow further (same delegator, earlier expiry, smaller scope). `AgentDenied` keeps staff and settings changes, deletion and export human-only. Agents never use support grants. This mirrors Dash's `authz.Narrow` semantics (persona ∩ requester ∩ scopes).

## 7. Audit

`Event` carries identifiers and roles only: type (`store.member.found|invite|accept|role_change|remove|leave`, `store.agent.delegate`, `store.support.open|close|access`), outcome and denial code, actor (ID, kind, tenant, on-behalf-of, platform), store and tenant, target, role before/after, reason, expiry, support grant ID, cross-tenant flag, time. Successful changes are audited inside the atomic mutation, so an audit failure (`audit_unavailable`) changes nothing; denials (escalation attempts included) are audited too.

## 8. Split of work

| Repository | Responsibility |
|---|---|
| Core (`commerce/storeaccess`, `auth/authz`) | Store role catalogue, membership/support contract, Guard, Service, generated tests |
| `krewire/auth` | Identity, tenant binding, tenant and platform role grants (`superadmin`, `support_admin`), `platform_roles` claim |
| `krewire/dash` | Workspace product: no stores; maps platform roles and delegation narrowing with the same semantics |
| Commerce products | Persist memberships and support grants (SQL adapter honouring `Mutate` atomicity), call `Guard` on every route, ship `Event`s to their audit ledger |

The `commerce` root package keeps its `errs`/`model`-only boundary; `storeaccess` depends on the standard library and `auth/authz` only (`TestImportBoundary`).
