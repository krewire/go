package prompt

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestNoteIntroOutroAndStatus(t *testing.T) {
	var out bytes.Buffer
	io := &IO{Out: &out}

	io.Intro("Setup")
	io.Note("Line 1\nLine 2", "Details")
	io.Info("Working")
	io.Warning("Careful")
	io.Error("Failed")
	io.Outro("Done")

	got := out.String()
	for _, want := range []string{"Setup", "Details", "│ Line 1", "│ Line 2", "Working", "Careful", "Failed", "Done"} {
		if !strings.Contains(got, want) {
			t.Fatalf("output missing %q:\n%s", want, got)
		}
	}
}

func TestTextConfirmSelectMultiSelect(t *testing.T) {
	var out bytes.Buffer
	in := strings.NewReader("\nAlice\ny\n2\n1,3\n")
	io := &IO{In: in, Out: &out}

	name, err := io.Text(TextOptions{
		Label:    "Your name",
		Required: true,
		Validate: func(s string) error {
			if len(s) < 2 {
				return errors.New("too short")
			}
			return nil
		},
	})
	if err != nil || name != "Alice" {
		t.Fatalf("Text = (%q, %v), want (Alice, nil)", name, err)
	}

	ok, err := io.Confirm("Proceed?", false)
	if err != nil || !ok {
		t.Fatalf("Confirm = (%v, %v), want (true, nil)", ok, err)
	}

	opts := []Option{
		{Value: "go", Label: "Go"},
		{Value: "ts", Label: "TypeScript"},
		{Value: "py", Label: "Python"},
	}
	lang, err := io.Select("Language", opts, "go")
	if err != nil || lang != "ts" {
		t.Fatalf("Select = (%q, %v), want (ts, nil)", lang, err)
	}

	multi, err := io.MultiSelect("Targets", opts, nil)
	if err != nil || len(multi) != 2 || multi[0] != "go" || multi[1] != "py" {
		t.Fatalf("MultiSelect = (%v, %v), want ([go py], nil)", multi, err)
	}
}

func TestTableAndProgress(t *testing.T) {
	var out bytes.Buffer
	io := &IO{Out: &out}

	io.Table([]string{"Module", "Status"}, [][]string{
		{"tui/core", "ready"},
		{"tui/term", "ready"},
	})
	io.Progress("Build", 3, 4, 20)

	got := out.String()
	for _, want := range []string{"Module", "Status", "tui/core", "ready", "Build", "75%"} {
		if !strings.Contains(got, want) {
			t.Fatalf("output missing %q:\n%s", want, got)
		}
	}
}

func TestSpinnerAndPassword(t *testing.T) {
	var out bytes.Buffer
	io := &IO{In: strings.NewReader("s3cr3t\n"), Out: &out}

	secret, err := io.Password(TextOptions{Label: "API Token", Required: true})
	if err != nil || secret != "s3cr3t" {
		t.Fatalf("Password = (%q, %v), want (s3cr3t, nil)", secret, err)
	}

	if err := io.Spinner("Deploying", func() error { return nil }); err != nil {
		t.Fatalf("Spinner failed: %v", err)
	}
	if !strings.Contains(out.String(), "✔ Deploying") {
		t.Fatalf("spinner output missing completion:\n%s", out.String())
	}
}
