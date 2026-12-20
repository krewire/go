package todoclient_test

import (
	"testing"

	"pkg.krewire.com/go/api/contract/clientgen"
	"pkg.krewire.com/go/api/contract/contracttest"
	"pkg.krewire.com/go/api/contract/examples/todo/todoapi"
)

// TestGeneratedClientIsCurrent regenerates the client and compares it with
// the committed file; KREWIRE_CONTRACT_UPDATE=1 rewrites it.
func TestGeneratedClientIsCurrent(t *testing.T) {
	src, err := clientgen.Generate(todoapi.Service(), clientgen.Options{
		Package:    "todoclient",
		DefsImport: "pkg.krewire.com/go/api/contract/examples/todo/todoapi",
	})
	if err != nil {
		t.Fatal(err)
	}
	contracttest.Golden(t, "todoclient.go", src)
}
