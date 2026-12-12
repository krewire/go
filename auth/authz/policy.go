package authz

import (
	"errors"
	"fmt"
	"slices"
)

// Effect is the outcome a rule or decision carries.
type Effect string

const (
	Allow Effect = "allow"
	Deny  Effect = "deny"
)

// RequestPermission, used in Rule.Permissions, requires a grant for the
// request's own "<resource type>:<action>".
const RequestPermission = "@request"

// Condition is a product-supplied fact check (ownership, assignment,
// membership, plan entitlement...). An error is treated as "unknown": it
// never satisfies an allow rule and always satisfies a deny rule.
type Condition struct {
	Name string
	Eval func(Request) (bool, error)
}

// Fact wraps a product callback as a named Condition.
func Fact(name string, eval func(Request) (bool, error)) Condition {
	return Condition{Name: name, Eval: eval}
}

// Owner holds when the resource is owned by the principal (or, under
// delegation, by the delegator). An unknown owner never matches.
func Owner() Condition {
	return Fact("owner", func(r Request) (bool, error) {
		return r.Resource.OwnerID != "" && r.Resource.OwnerID == r.Principal.OnBehalfOf(), nil
	})
}

// Assigned holds when the principal (or delegator) is an explicit assignee.
func Assigned() Condition {
	return Fact("assigned", func(r Request) (bool, error) {
		s := r.Principal.OnBehalfOf()
		return s != "" && slices.Contains(r.Resource.Assignees, s), nil
	})
}

// OwnerOrAssigned holds when Owner or Assigned holds.
func OwnerOrAssigned() Condition {
	o, a := Owner(), Assigned()
	return Fact("owner_or_assigned", func(r Request) (bool, error) {
		if ok, _ := o.Eval(r); ok {
			return true, nil
		}
		return a.Eval(r)
	})
}

// Attr holds when the resource attribute key is present and equals value.
func Attr(key, value string) Condition {
	return Fact("attr:"+key, func(r Request) (bool, error) {
		v, ok := r.Resource.Attributes[key]
		return ok && v == value, nil
	})
}

// Rule is one allow or deny statement. Every non-empty field narrows it:
// Actions and Resources must match, the principal must hold any of Roles,
// all of Permissions and be one of Kinds, and every Condition must hold.
type Rule struct {
	ID          string
	Effect      Effect
	Actions     []string // declared actions or "*"
	Resources   []string // declared resource types or "*"
	Roles       []string // any-of; empty means no role requirement
	Permissions []string // all-of; Auth format or RequestPermission
	Kinds       []Kind   // any-of; empty means every kind
	Conditions  []Condition
	// CrossTenant lets this allow rule match a resource in another tenant,
	// and only for a Platform principal acting without delegation.
	CrossTenant bool
}

// Policy is a product's authorization policy: its vocabulary (actions and
// resource types; anything else is denied as unknown) and ordered rules.
type Policy struct {
	Name      string
	Version   string
	Actions   []string
	Resources []string
	Rules     []Rule
}

// ErrInvalidPolicy reports a policy that cannot be compiled.
var ErrInvalidPolicy = errors.New("authz: invalid policy")

type compiledRule struct {
	Rule
	perms []Permission // parsed Permissions; zero value marks RequestPermission
}

// Evaluator evaluates requests against one compiled, immutable Policy. It is
// safe for concurrent use.
type Evaluator struct {
	id        string
	actions   map[string]bool
	resources map[string]bool
	rules     []compiledRule
}

// New validates and compiles p. Validation is strict so that mistakes fail
// at startup instead of silently widening or narrowing access at runtime.
func New(p Policy) (*Evaluator, error) {
	bad := func(format string, args ...any) (*Evaluator, error) {
		return nil, fmt.Errorf("%w: %s", ErrInvalidPolicy, fmt.Sprintf(format, args...))
	}
	if p.Name == "" || p.Version == "" {
		return bad("name and version are required")
	}
	e := &Evaluator{id: p.Name + "@" + p.Version}
	var err error
	if e.actions, err = vocabulary("action", p.Actions); err != nil {
		return bad("%v", err)
	}
	if e.resources, err = vocabulary("resource", p.Resources); err != nil {
		return bad("%v", err)
	}
	seen := map[string]bool{}
	for i, r := range p.Rules {
		if r.ID == "" || seen[r.ID] {
			return bad("rule %d: id must be non-empty and unique", i)
		}
		seen[r.ID] = true
		if r.Effect != Allow && r.Effect != Deny {
			return bad("rule %s: effect must be allow or deny", r.ID)
		}
		if r.CrossTenant && r.Effect != Allow {
			return bad("rule %s: only allow rules can be cross-tenant", r.ID)
		}
		if err := known(r.Actions, e.actions); err != nil {
			return bad("rule %s: action %v", r.ID, err)
		}
		if err := known(r.Resources, e.resources); err != nil {
			return bad("rule %s: resource %v", r.ID, err)
		}
		c := compiledRule{Rule: cloneRule(r)}
		for _, s := range r.Permissions {
			if s == RequestPermission {
				c.perms = append(c.perms, Permission{})
				continue
			}
			pm, err := ParsePermission(s)
			if err != nil {
				return bad("rule %s: %v", r.ID, err)
			}
			c.perms = append(c.perms, pm)
		}
		for _, k := range r.Kinds {
			if !k.valid() {
				return bad("rule %s: unknown kind %q", r.ID, k)
			}
		}
		for _, cond := range r.Conditions {
			if cond.Name == "" || cond.Eval == nil {
				return bad("rule %s: condition needs a name and an Eval func", r.ID)
			}
		}
		e.rules = append(e.rules, c)
	}
	return e, nil
}

// ID returns "name@version" of the compiled policy.
func (e *Evaluator) ID() string { return e.id }

func vocabulary(what string, names []string) (map[string]bool, error) {
	if len(names) == 0 {
		return nil, fmt.Errorf("at least one %s must be declared", what)
	}
	m := make(map[string]bool, len(names))
	for _, n := range names {
		if n == "" || n == "*" || m[n] {
			return nil, fmt.Errorf("%s %q must be non-empty, not a wildcard, and unique", what, n)
		}
		m[n] = true
	}
	return m, nil
}

func known(names []string, vocab map[string]bool) error {
	if len(names) == 0 {
		return errors.New("list must not be empty")
	}
	for _, n := range names {
		if n != "*" && !vocab[n] {
			return fmt.Errorf("%q is not declared", n)
		}
	}
	return nil
}

func cloneRule(r Rule) Rule {
	r.Actions = slices.Clone(r.Actions)
	r.Resources = slices.Clone(r.Resources)
	r.Roles = slices.Clone(r.Roles)
	r.Permissions = slices.Clone(r.Permissions)
	r.Kinds = slices.Clone(r.Kinds)
	r.Conditions = slices.Clone(r.Conditions)
	return r
}
