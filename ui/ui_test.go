package ui_test

import (
	"testing"

	"pkg.krewire.com/go/ui"
)

func TestUnifiedUI(t *testing.T) {
	if ui.NewStyleCompiler() == nil {
		t.Fatal("expected StyleCompiler")
	}
	if ui.NewTSCompiler() == nil {
		t.Fatal("expected TSCompiler")
	}
	if _, err := ui.ParseKiw("<div>hello</div>"); err != nil {
		t.Fatalf("ParseKiw: %v", err)
	}
}
