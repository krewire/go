package workgraph

import (
	"slices"
	"testing"
)

// TestRepositoryGraph discovers this repository with its own manifest: the
// graph must be acyclic, and core invariants must be visible as graph facts.
func TestRepositoryGraph(t *testing.T) {
	ws, err := Discover("../..", nil)
	if err != nil {
		t.Fatal(err)
	}
	g := ws.Graph
	if err := g.Validate(); err != nil {
		t.Fatal(err)
	}
	const mod = "pkg.krewire.com/go"
	errs := NodeID(KindPackage, mod+"/core/errors")
	for _, dep := range g.Dependencies(NodeID(KindPackage, mod+"/core/model"), true) {
		if n, _ := g.Node(dep); n.Kind == KindPackage && dep != errs {
			t.Errorf("pkg/model transitively depends on %s", dep)
		}
	}
	a := ws.Affected([]string{"core/errors/error.go"}, AffectedOptions{})
	for _, want := range []string{NodeID(KindPackage, mod+"/core/errors"), NodeID(KindPackage, mod+"/core/model")} {
		if _, ok := a.Cause(want); !ok {
			t.Errorf("pkg/errs change does not affect %s", want)
		}
	}
	docs := ws.Affected([]string{"docs/index.md"}, AffectedOptions{})
	if len(docs.Nodes) != 0 || !slices.Equal(docs.Unowned, []string{"docs/index.md"}) {
		t.Errorf("docs change affected %v", docs.Nodes)
	}
	if _, err := BuildTasks(g, DefaultTasks()); err != nil {
		t.Fatal(err)
	}
}
