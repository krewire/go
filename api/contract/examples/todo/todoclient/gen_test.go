package todoclient_test

import (
	"testing"

	"go.krewire.com/api/contract/clientgen"
	"go.krewire.com/api/contract/contracttest"
	"go.krewire.com/api/contract/examples/todo/todoapi"
)

// TestGeneratedClientIsCurrent regenerates the client and compares it with
// the committed file; KREWIRE_CONTRACT_UPDATE=1 rewrites it.
func TestGeneratedClientIsCurrent(t *testing.T) {
	src, err := clientgen.Generate(todoapi.Service(), clientgen.Options{
		Package:    "todoclient",
		DefsImport: "go.krewire.com/api/contract/examples/todo/todoapi",
	})
	if err != nil {
		t.Fatal(err)
	}
	contracttest.Golden(t, "todoclient.go", src)
}
