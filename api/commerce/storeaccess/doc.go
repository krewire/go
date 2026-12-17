// Package storeaccess is the per-store staff role contract for multi-tenant
// commerce applications (krewire/krewire#849).
//
// Authority has two levels:
//
//   - Platform roles come from Krewire Auth: the platform_roles claim
//     ("superadmin" operates the platform, "support_admin" is support staff)
//     mapped onto authz.Principal.Platform by a trusted authz.Mapper, and the
//     tenant role of a merchant account (MEMBER) in the roles claim. Platform
//     authority never reaches store data implicitly.
//   - Store roles are product data: a Membership binds one subject (a human
//     or an agent) to one store with one Role. A store belongs to exactly one
//     tenant; members act only inside that tenant.
//
// The role × resource × action Matrix is the single source of truth. It is
// compiled into a core auth/authz Policy, rendered into the documentation
// and expanded into the test suite, so the three cannot drift.
//
// Guard decides each request from the live membership record (no cached
// grants), so removing a membership revokes access on the next request.
// Platform operators reach a store only through an explicit, time-boxed and
// audited SupportGrant. Agents hold store roles through the same membership
// model, always under a human delegator whose own live role is their
// ceiling. Service implements the membership lifecycle (found, invite,
// accept, change role, remove, leave, delegate, support) with escalation
// checks, the last-owner invariant and a mandatory audit trail.
//
// The package depends only on the standard library and core auth/authz.
package storeaccess

// ContractVersion identifies the store-access contract; it is stamped on
// every audit Event. Breaking changes bump it.
const ContractVersion = "krewire.commerce.storeaccess/v1"
