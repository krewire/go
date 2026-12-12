// Package authz is Krewire's resource-scoped authorization contract: it
// decides whether a verified principal may perform an action on a specific
// resource inside a tenant scope.
//
// Role gates (sec.WithRoles, web.WithRoles) answer "who is this caller";
// authz answers "may this caller do this to that resource". A decision is
// made by one deterministic Evaluator, shared by every surface:
//
//   - service code calls Authorizer.Check before reads and writes;
//   - plain net/http code uses Authorizer.Middleware;
//   - sec.Authorize and web.Authorize adapt the same Authorizer to the
//     sec.Policy and web.Policy gates, so both stacks decide identically.
//
// The contract is fail-closed: anonymous principals, missing or mismatched
// tenant context, unknown actions or resource types, incomplete resource
// facts, expired delegations, failing conditions and the absence of a
// matching allow rule all deny. A matching deny rule always wins over any
// allow rule. Cross-tenant access is denied unless an allow rule is marked
// CrossTenant and the principal carries platform authority granted by a
// trusted Mapper, never by a role string supplied with the request.
//
// Products own their resource types, actions, role-to-permission catalogs and
// conditions (ownership, assignment, membership); core owns the evaluation
// mechanism. Permission strings follow the Krewire Auth "resource:action"
// format and matching semantics.
package authz

// ContractVersion identifies the authorization request/decision contract.
// It is recorded on every Decision so audit consumers can tell which
// semantics produced it. Breaking changes to the contract bump it.
const ContractVersion = "krewire.authz/v1"
