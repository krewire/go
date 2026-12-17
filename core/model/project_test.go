package model

import "testing"

func TestProjectValidate(t *testing.T) {
	cases := []struct {
		p  Project
		ok bool
	}{
		{Project{Name: "demo"}, true},
		{Project{Name: "my-app", ModulePath: "example.com/my-app"}, true},
		{Project{Name: "fluid-proj"}, true},
		{Project{Name: ""}, false},
		{Project{Name: "Bad_Name"}, false},
		{Project{Name: "demo", ModulePath: "example.com/a/../b"}, false},
		{Project{Name: "demo", ModulePath: "example.com//a"}, false},
		{Project{Name: "demo", ModulePath: "/leading"}, false},
		{Project{Name: "demo", ModulePath: "trailing/"}, false},
	}
	for i, c := range cases {
		err := c.p.Validate()
		if c.ok && err != nil {
			t.Errorf("case %d Validate error = %v, want nil", i, err)
		}
		if !c.ok && err == nil {
			t.Errorf("case %d Validate succeeded, want error", i)
		}
	}
}
