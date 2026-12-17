package authz

import (
	"fmt"
	"net/http"
	"slices"
	"time"
)

// Reason is a stable, machine-readable explanation code.
type Reason string

const (
	ReasonAllowed            Reason = "allowed"
	ReasonNoPolicy           Reason = "no_policy"
	ReasonUnauthenticated    Reason = "unauthenticated"
	ReasonInvalidPrincipal   Reason = "invalid_principal"
	ReasonMissingTenant      Reason = "missing_tenant"
	ReasonUnknownAction      Reason = "unknown_action"
	ReasonUnknownResource    Reason = "unknown_resource"
	ReasonIncompleteResource Reason = "incomplete_resource"
	ReasonUnresolvedResource Reason = "unresolved_resource"
	ReasonScopeMismatch      Reason = "scope_mismatch"
	ReasonDelegationInvalid  Reason = "delegation_invalid"
	ReasonDelegationExceeded Reason = "delegation_exceeded"
	ReasonExplicitDeny       Reason = "explicit_deny"
	ReasonCrossTenant        Reason = "cross_tenant"
	ReasonNoMatchingRule     Reason = "no_matching_rule"
)

// Step explains how one rule was evaluated. Detail names the first unmet
// requirement ("action", "resource", "role", "permission", "kind",
// "condition:<name>", "tenant") or, for a matched rule, "matched".
type Step struct {
	Rule    string `json:"rule"`
	Effect  Effect `json:"effect"`
	Matched bool   `json:"matched"`
	Detail  string `json:"detail"`
}

// Decision is the structured, audit-safe outcome. It carries identifiers
// only: no credentials, claims, attributes, owners or assignees.
type Decision struct {
	Contract        string    `json:"contract"`
	Policy          string    `json:"policy,omitempty"`
	Effect          Effect    `json:"effect"`
	Reason          Reason    `json:"reason"`
	Rule            string    `json:"rule,omitempty"`
	Subject         string    `json:"subject,omitempty"`
	Kind            Kind      `json:"kind,omitempty"`
	OnBehalfOf      string    `json:"on_behalf_of,omitempty"`
	PrincipalTenant string    `json:"principal_tenant,omitempty"`
	Platform        bool      `json:"platform,omitempty"`
	Action          string    `json:"action"`
	ResourceType    string    `json:"resource_type"`
	ResourceID      string    `json:"resource_id,omitempty"`
	ResourceTenant  string    `json:"resource_tenant,omitempty"`
	CrossTenant     bool      `json:"cross_tenant,omitempty"`
	Time            time.Time `json:"time,omitzero"`
	Trace           []Step    `json:"trace,omitempty"`
}

// Allowed reports whether the decision permits the request.
func (d Decision) Allowed() bool { return d.Effect == Allow && d.Reason == ReasonAllowed }

// HTTPStatus maps the decision onto HTTP: 200 when allowed, 401 when the
// caller is unauthenticated, 403 for every other denial. Denials do not
// distinguish "exists elsewhere" from "forbidden", avoiding enumeration.
func (d Decision) HTTPStatus() int {
	switch {
	case d.Allowed():
		return http.StatusOK
	case d.Reason == ReasonUnauthenticated:
		return http.StatusUnauthorized
	default:
		return http.StatusForbidden
	}
}

func newDecision(req Request) Decision {
	p := req.Principal
	return Decision{
		Contract: ContractVersion, Effect: Deny,
		Subject: p.Subject, Kind: p.Kind, OnBehalfOf: p.OnBehalfOf(), PrincipalTenant: p.TenantID,
		Platform: p.Platform, Action: req.Action, ResourceType: req.Resource.Type,
		ResourceID: req.Resource.ID, ResourceTenant: req.Resource.TenantID, Time: req.Time,
	}
}

func (d Decision) deny(r Reason, rule string) Decision {
	d.Effect, d.Reason, d.Rule = Deny, r, rule
	return d
}

// Evaluate decides req. It is deterministic for deterministic conditions:
// rules are checked in declaration order, every matching deny wins over any
// allow (the first matching deny is reported), and the absence of a
// matching allow denies. A nil Evaluator denies everything.
func (e *Evaluator) Evaluate(req Request) Decision {
	d := newDecision(req)
	if e == nil {
		return d.deny(ReasonNoPolicy, "")
	}
	d.Policy = e.id
	if r := e.precheck(req); r != "" {
		return d.deny(r, "")
	}
	d.CrossTenant = req.Principal.TenantID != req.Resource.TenantID
	allow := ""
	for _, r := range e.rules {
		detail := r.match(req, d.CrossTenant)
		d.Trace = append(d.Trace, Step{Rule: r.ID, Effect: r.Effect, Matched: detail == "matched", Detail: detail})
		if detail != "matched" {
			continue
		}
		if r.Effect == Deny {
			return d.deny(ReasonExplicitDeny, r.ID)
		}
		if allow == "" {
			allow = r.ID
		}
	}
	switch {
	case allow != "":
		d.Effect, d.Reason, d.Rule = Allow, ReasonAllowed, allow
		return d
	case d.CrossTenant:
		return d.deny(ReasonCrossTenant, "")
	default:
		return d.deny(ReasonNoMatchingRule, "")
	}
}

// precheck applies the fail-closed structural checks; "" means pass.
func (e *Evaluator) precheck(req Request) Reason {
	p, res := req.Principal, req.Resource
	switch {
	case !p.Authenticated():
		return ReasonUnauthenticated
	case !p.Kind.valid():
		return ReasonInvalidPrincipal
	case p.TenantID == "":
		return ReasonMissingTenant
	case !e.actions[req.Action]:
		return ReasonUnknownAction
	case !e.resources[res.Type]:
		return ReasonUnknownResource
	case res.TenantID == "":
		return ReasonIncompleteResource
	case req.ScopeTenant != "" && req.ScopeTenant != res.TenantID:
		return ReasonScopeMismatch
	case p.Kind == KindAgent && p.Delegation == nil:
		return ReasonDelegationInvalid
	}
	if dl := p.Delegation; dl != nil {
		if dl.Delegator == "" || dl.ExpiresAt.IsZero() || req.Time.IsZero() || !req.Time.Before(dl.ExpiresAt) {
			return ReasonDelegationInvalid
		}
		if !grants(dl.Scope, req.Action, res.Type) {
			return ReasonDelegationExceeded
		}
	}
	return ""
}

// match returns "matched" or the first unmet requirement.
func (r compiledRule) match(req Request, cross bool) string {
	p := req.Principal
	switch {
	case !slices.Contains(r.Actions, "*") && !slices.Contains(r.Actions, req.Action):
		return "action"
	case !slices.Contains(r.Resources, "*") && !slices.Contains(r.Resources, req.Resource.Type):
		return "resource"
	case len(r.Kinds) > 0 && !slices.Contains(r.Kinds, p.Kind):
		return "kind"
	case len(r.Roles) > 0 && !slices.ContainsFunc(r.Roles, p.HasRole):
		return "role"
	}
	for _, need := range r.perms {
		if need == (Permission{}) {
			need = Permission{Resource: req.Resource.Type, Action: req.Action}
		}
		if !grants(p.Permissions, need.Action, need.Resource) {
			return "permission"
		}
	}
	// Tenant isolation is checked independently of roles and permissions:
	// an allow rule only crosses tenants on the explicit platform path.
	if r.Effect == Allow && cross && !(r.CrossTenant && p.Platform && p.Delegation == nil) {
		return "tenant"
	}
	for _, c := range r.Conditions {
		ok, err := c.eval(req)
		if err != nil {
			if r.Effect == Deny {
				return "matched" // unknown facts never weaken a deny
			}
			return "condition:" + c.Name
		}
		if !ok {
			return "condition:" + c.Name
		}
	}
	return "matched"
}

// eval runs the product callback, converting a panic into an error so a
// faulty fact source fails closed instead of crashing the caller.
func (c Condition) eval(req Request) (ok bool, err error) {
	defer func() {
		if v := recover(); v != nil {
			ok, err = false, fmt.Errorf("authz: condition %s panicked: %v", c.Name, v)
		}
	}()
	return c.Eval(req)
}
