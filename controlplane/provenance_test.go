package controlplane

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestDeploymentProvenancePersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prov.db")
	want := &LaunchProvenance{
		Origin: OriginAgent, ActorID: "user_1", SessionID: "sess_1", Client: "krew/0.4.0",
		TaskID: "task-9", AgentID: "krew-agent", AgentRunID: "run-42",
		ApprovalID: "appr-7", ApprovalDecision: "approved", ApprovedBy: "user_2",
		PolicyContext:    map[string]string{"policy": "deploy-v1"},
		IsolationMode:    "strict_enforced",
		IsolationProfile: "namespace_sandbox",
	}
	for name, open := range map[string]func() Store{
		"memory": func() Store { return NewMemoryStore() },
		"sqlite": func() Store {
			s, err := NewSQLiteStore(path)
			if err != nil {
				t.Fatal(err)
			}
			return s
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := open()
			ten := s.CreateTenant("T", "free")
			proj, err := s.CreateProject(ten.ID, "App", "prov-"+name, "app", nil)
			if err != nil {
				t.Fatal(err)
			}
			dep, err := s.CreateDeployment(ten.ID, proj.ID, "sha")
			if err != nil {
				t.Fatal(err)
			}
			if err := s.SetDeploymentProvenance(dep.ID, want); err != nil {
				t.Fatal(err)
			}
			want.PolicyContext["policy"] = "mutated-after-store"
			defer func() { want.PolicyContext["policy"] = "deploy-v1" }()
			if name == "sqlite" {
				_ = s.Close()
				if s, err = NewSQLiteStore(path); err != nil {
					t.Fatal(err)
				}
			}
			defer s.Close()
			got, err := s.GetDeployment(ten.ID, dep.ID)
			if err != nil {
				t.Fatal(err)
			}
			exp := *want
			exp.PolicyContext = map[string]string{"policy": "deploy-v1"}
			if !reflect.DeepEqual(got.Provenance, &exp) {
				t.Fatalf("provenance = %+v, want %+v", got.Provenance, &exp)
			}
			if err := s.SetDeploymentProvenance("dep_missing", want); err == nil {
				t.Fatal("provenance recorded for a missing deployment")
			}
		})
	}
}
