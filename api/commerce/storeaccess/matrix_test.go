package storeaccess

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth/authz"
)

func TestPolicyCompiles(t *testing.T) {
	if _, err := authz.New(Policy()); err != nil {
		t.Fatal(err)
	}
	for _, c := range Matrix {
		if c.Role != RoleSupport && !c.Role.Valid() {
			t.Errorf("matrix cell for unknown role %q", c.Role)
		}
		for _, a := range c.Actions {
			if !strings.Contains(strings.Join(Actions, ","), a) {
				t.Errorf("undeclared action %q", a)
			}
		}
	}
	if RoleSupport.Valid() {
		t.Fatal("support must not be grantable by membership")
	}
	for _, r := range MemberRoles {
		for _, s := range r.PermissionStrings() {
			if _, err := authz.ParsePermission(s); err != nil {
				t.Errorf("%s: %v", r, err)
			}
		}
	}
}

// TestMatrixGeneratedHumanSuite expands the Matrix into one HTTP-mapped
// assertion per role × resource × action (single record and collection):
// the Guard allows exactly the listed cells and answers 403 elsewhere.
func TestMatrixGeneratedHumanSuite(t *testing.T) {
	e := newEnv(t)
	for _, r := range MemberRoles {
		e.seed(member(storeA, "u-"+string(r), r))
	}
	n := 0
	for _, r := range MemberRoles {
		for _, res := range Resources {
			for _, act := range Actions {
				for _, id := range []string{"", "rec-1"} {
					d := e.g.Decide(context.Background(), userP("u-"+string(r), "ten_1"), act, on(storeA, res, id))
					want := http.StatusForbidden
					if r.Allows(res, act) {
						want = http.StatusOK
					}
					if d.HTTPStatus() != want || (want == http.StatusOK) != d.Allowed() {
						t.Errorf("%s %s %s id=%q: status %d (%s), want %d", r, res, act, id, d.HTTPStatus(), d.Reason, want)
					}
					if d.Access != AccessMember || d.Role != r {
						t.Errorf("%s: access %s role %s", r, d.Access, d.Role)
					}
					n++
				}
			}
		}
	}
	if want := len(MemberRoles) * len(Resources) * len(Actions) * 2; n != want {
		t.Fatalf("ran %d cases, want %d", n, want)
	}
}

// TestMatrixGeneratedAgentSuite expands agent role × delegator role ×
// resource × action: an agent is allowed only when its own role, its
// delegator's live role and AgentDenied all allow (never more than the
// human who delegated). Memberships are seeded directly so even data that
// Service would refuse (agent role above the delegator) stays bounded.
func TestMatrixGeneratedAgentSuite(t *testing.T) {
	e := newEnv(t)
	exp := t0.Add(time.Hour)
	for _, dr := range MemberRoles {
		e.seed(member(storeA, "h-"+string(dr), dr))
		for _, ar := range MemberRoles {
			e.seed(agentMember(storeA, fmt.Sprintf("a-%s-%s", dr, ar), ar, "h-"+string(dr), exp))
		}
	}
	for _, dr := range MemberRoles {
		for _, ar := range MemberRoles {
			p := agentP(fmt.Sprintf("a-%s-%s", dr, ar), "ten_1")
			for _, res := range Resources {
				for _, act := range Actions {
					d := e.g.Decide(context.Background(), p, act, on(storeA, res, ""))
					want := ar.Allows(res, act) && dr.Allows(res, act) && AgentAllowed(res, act)
					if d.Allowed() != want {
						t.Errorf("agent %s for %s: %s %s = %v (%s), want %v", ar, dr, res, act, d.Allowed(), d.Reason, want)
					}
					if d.Allowed() && (d.OnBehalfOf != "h-"+string(dr) || d.Access != AccessAgent) {
						t.Errorf("agent decision not attributed to delegator: %+v", d)
					}
				}
			}
		}
	}
}

func TestCovers(t *testing.T) {
	cases := []struct {
		a, b Role
		want bool
	}{
		{RoleOwner, RoleManager, true}, {RoleOwner, RoleOwner, true},
		{RoleManager, RoleOwner, false}, {RoleManager, RoleCS, true}, {RoleManager, RoleContentEditor, true},
		{RoleManager, RoleFinanceViewer, true}, {RoleCS, RoleManager, false}, {RoleCS, RoleFinanceViewer, false},
		{RoleContentEditor, RoleCS, false}, {RoleFinanceViewer, RoleCS, false},
	}
	for _, c := range cases {
		if got := c.a.Covers(c.b); got != c.want {
			t.Errorf("%s covers %s = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

const (
	docPath  = "../../../docs/modules/storeaccess.md"
	docBegin = "<!-- BEGIN GENERATED STORE MATRIX -->\n"
	docEnd   = "<!-- END GENERATED STORE MATRIX -->"
)

// TestMatrixDocIsCurrent keeps the documented table generated from the
// Matrix. Regenerate with STOREACCESS_UPDATE_DOC=1.
func TestMatrixDocIsCurrent(t *testing.T) {
	raw, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	i, j := strings.Index(doc, docBegin), strings.Index(doc, docEnd)
	if i < 0 || j < i {
		t.Fatal("generated matrix markers missing")
	}
	want := doc[:i+len(docBegin)] + MarkdownMatrix() + doc[j:]
	if want == doc {
		return
	}
	if os.Getenv("STOREACCESS_UPDATE_DOC") == "1" {
		if err := os.WriteFile(docPath, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Fatal("docs/modules/storeaccess.md matrix is stale; run STOREACCESS_UPDATE_DOC=1 go test ./storeaccess -run TestMatrixDocIsCurrent")
}
