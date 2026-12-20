package storeaccess

import (
	"fmt"
	"slices"
	"strings"

	"pkg.krewire.com/go/security/auth/authz"
)

// MatrixVersion versions the role catalogue; it is recorded in the compiled
// policy ID ("commerce.store@<MatrixVersion>") and therefore in every
// decision.
const MatrixVersion = "2026-12-11.1"

// Role is a store role. Roles are bound to one store by a Membership.
type Role string

const (
	// RoleOwner holds every action on every store resource. A store always
	// keeps at least one active owner.
	RoleOwner Role = "owner"
	// RoleManager runs the store day to day: catalogue, orders, customers,
	// settings and non-owner staff, with read-only finance.
	RoleManager Role = "manager"
	// RoleCS is customer service and order handling.
	RoleCS Role = "cs"
	// RoleContentEditor manages products and pages.
	RoleContentEditor Role = "content_editor"
	// RoleFinanceViewer reads finance and orders.
	RoleFinanceViewer Role = "finance_viewer"
	// RoleSupport is the read-only break-glass role of a platform operator
	// holding an active SupportGrant. It is never granted by membership.
	RoleSupport Role = "support"
)

// Store resource types (authz resource types and Auth permission resources).
const (
	ResOrders    = "orders"
	ResProducts  = "products"
	ResPages     = "pages"
	ResCustomers = "customers"
	ResFinance   = "finance"
	ResSettings  = "settings"
	ResStaff     = "staff"
)

// Actions. "list" addresses a collection (Target.ID empty); "export" is
// bulk extraction and is kept apart from "read".
const (
	ActList   = "list"
	ActRead   = "read"
	ActCreate = "create"
	ActUpdate = "update"
	ActDelete = "delete"
	ActExport = "export"
)

// Resources and Actions are the declared vocabulary, in display order.
var (
	Resources = []string{ResOrders, ResProducts, ResPages, ResCustomers, ResFinance, ResSettings, ResStaff}
	Actions   = []string{ActList, ActRead, ActCreate, ActUpdate, ActDelete, ActExport}
	// MemberRoles are the roles a Membership may carry, in authority order.
	MemberRoles = []Role{RoleOwner, RoleManager, RoleCS, RoleContentEditor, RoleFinanceViewer}
)

// Cell grants Role the Actions on Resource.
type Cell struct {
	Role     Role
	Resource string
	Actions  []string
}

var (
	all      = Actions
	readOnly = []string{ActList, ActRead}
	editable = []string{ActList, ActRead, ActCreate, ActUpdate, ActDelete}
)

// Matrix is the single source of truth for store authority. Anything not
// listed is denied. AgentDenied further restricts agent principals.
var Matrix = []Cell{
	{RoleOwner, ResOrders, all}, {RoleOwner, ResProducts, all}, {RoleOwner, ResPages, all},
	{RoleOwner, ResCustomers, all}, {RoleOwner, ResFinance, all}, {RoleOwner, ResSettings, all},
	{RoleOwner, ResStaff, all},

	{RoleManager, ResOrders, all}, {RoleManager, ResProducts, all}, {RoleManager, ResPages, all},
	{RoleManager, ResCustomers, all}, {RoleManager, ResFinance, []string{ActList, ActRead, ActExport}},
	{RoleManager, ResSettings, []string{ActList, ActRead, ActUpdate}}, {RoleManager, ResStaff, editable},

	{RoleCS, ResOrders, []string{ActList, ActRead, ActUpdate}},
	{RoleCS, ResCustomers, []string{ActList, ActRead, ActUpdate}},
	{RoleCS, ResProducts, readOnly},

	{RoleContentEditor, ResProducts, editable}, {RoleContentEditor, ResPages, editable},

	{RoleFinanceViewer, ResFinance, []string{ActList, ActRead, ActExport}},
	{RoleFinanceViewer, ResOrders, readOnly},

	{RoleSupport, ResOrders, readOnly}, {RoleSupport, ResProducts, readOnly}, {RoleSupport, ResPages, readOnly},
	{RoleSupport, ResCustomers, readOnly}, {RoleSupport, ResFinance, readOnly}, {RoleSupport, ResSettings, readOnly},
	{RoleSupport, ResStaff, readOnly},
}

// AgentRule is a deny that applies to agent principals whatever their role.
type AgentRule struct {
	ID        string
	Resources []string // "*" for every resource
	Actions   []string // "*" for every action
}

// AgentDenied lists what agents may never do, even when their role and their
// delegator's role allow it: staff and settings changes, deletion and bulk
// export stay human-only.
var AgentDenied = []AgentRule{
	{ID: "deny-agent-staff-change", Resources: []string{ResStaff}, Actions: []string{ActCreate, ActUpdate, ActDelete}},
	{ID: "deny-agent-settings-change", Resources: []string{ResSettings}, Actions: []string{ActCreate, ActUpdate, ActDelete}},
	{ID: "deny-agent-delete", Resources: []string{"*"}, Actions: []string{ActDelete}},
	{ID: "deny-agent-export", Resources: []string{"*"}, Actions: []string{ActExport}},
}

// Valid reports whether r is a role a Membership may carry.
func (r Role) Valid() bool { return slices.Contains(MemberRoles, r) }

// Claim is the role string the Guard puts on the per-store principal. The
// "store." prefix keeps it apart from Auth tenant and platform roles.
func (r Role) Claim() string { return "store." + string(r) }

// Allows reports whether the Matrix grants r the action on resource.
func (r Role) Allows(resource, action string) bool {
	for _, c := range Matrix {
		if c.Role == r && c.Resource == resource && slices.Contains(c.Actions, action) {
			return true
		}
	}
	return false
}

// PermissionStrings returns r's grants in Krewire Auth "resource:action"
// format, for registering store roles with Auth rbac or showing them in UIs.
func (r Role) PermissionStrings() []string {
	var out []string
	for _, c := range Matrix {
		if c.Role != r {
			continue
		}
		for _, a := range c.Actions {
			out = append(out, c.Resource+":"+a)
		}
	}
	return out
}

// Permissions returns r's grants as authz permissions.
func (r Role) Permissions() []authz.Permission {
	var out []authz.Permission
	for _, s := range r.PermissionStrings() {
		p, err := authz.ParsePermission(s)
		if err != nil {
			panic(err) // the Matrix is static and validated by tests
		}
		out = append(out, p)
	}
	return out
}

// Covers reports whether r holds every grant of other, the no-escalation
// test used for invitations, role changes, removals and agent delegation.
func (r Role) Covers(other Role) bool {
	for _, p := range other.Permissions() {
		if !r.Allows(p.Resource, p.Action) {
			return false
		}
	}
	return true
}

// AgentAllowed reports whether no AgentDenied rule covers the action.
func AgentAllowed(resource, action string) bool {
	return agentDenyRule(resource, action) == ""
}

func agentDenyRule(resource, action string) string {
	for _, d := range AgentDenied {
		if (slices.Contains(d.Resources, "*") || slices.Contains(d.Resources, resource)) &&
			(slices.Contains(d.Actions, "*") || slices.Contains(d.Actions, action)) {
			return d.ID
		}
	}
	return ""
}

// Policy compiles the Matrix and AgentDenied into a core authz Policy: one
// allow rule per cell requiring the store role claim and the request's own
// permission, the support cells marked CrossTenant (platform path), and one
// explicit agent deny rule per AgentDenied entry.
func Policy() authz.Policy {
	p := authz.Policy{Name: "commerce.store", Version: MatrixVersion, Actions: Actions, Resources: Resources}
	for _, d := range AgentDenied {
		p.Rules = append(p.Rules, authz.Rule{ID: d.ID, Effect: authz.Deny, Kinds: []authz.Kind{authz.KindAgent},
			Resources: d.Resources, Actions: d.Actions})
	}
	for _, c := range Matrix {
		p.Rules = append(p.Rules, authz.Rule{
			ID: "allow-" + string(c.Role) + "-" + c.Resource, Effect: authz.Allow,
			Actions: c.Actions, Resources: []string{c.Resource},
			Roles: []string{c.Role.Claim()}, Permissions: []string{authz.RequestPermission},
			CrossTenant: c.Role == RoleSupport,
		})
	}
	return p
}

// MarkdownMatrix renders the generated access table for the documentation.
// Cells: "Y" allowed, "-" denied; the agent column shows "Delegated" when an
// agent may act (bounded by its own role and its delegator's live role) and
// "Never" when an AgentDenied rule forbids it.
func MarkdownMatrix() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Matrix version `%s`, generated from `storeaccess.Matrix` and `storeaccess.AgentDenied`.\n\n", MatrixVersion)
	roles := append(slices.Clone(MemberRoles), RoleSupport)
	b.WriteString("| Resource | Action |")
	for _, r := range roles {
		fmt.Fprintf(&b, " %s |", r)
	}
	b.WriteString(" agent |\n|---|---|")
	b.WriteString(strings.Repeat("---|", len(roles)+1))
	b.WriteString("\n")
	for _, res := range Resources {
		for _, act := range Actions {
			fmt.Fprintf(&b, "| `%s` | `%s` |", res, act)
			for _, r := range roles {
				cell := "-"
				if r.Allows(res, act) {
					cell = "Y"
				}
				fmt.Fprintf(&b, " %s |", cell)
			}
			if AgentAllowed(res, act) {
				b.WriteString(" Delegated |\n")
			} else {
				b.WriteString(" Never |\n")
			}
		}
	}
	return b.String()
}
