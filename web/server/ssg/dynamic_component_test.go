package ssg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDynamicComponentEndToEndWizardAndFallback(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("components/StepAccount.kiw", `<div data-step="account">Account:{email}</div>`)
	write("components/StepReview.kiw", `<div data-step="review">Review:{summary}</div>`)
	write("components/StepEmpty.kiw", `<div data-step="empty">Select a step</div>`)
	write("layouts/Base.kiw", `<!doctype html><html><body>{content}</body></html>`)
	write("pages/wizard.kiw", `---
title: Wizard
layout: Base
---
<main>
  <component is={activeStep} fallback="StepEmpty" props={stepProps} />
</main>`)

	s, err := LoadFromDir(dir)
	if err != nil {
		t.Fatalf("LoadFromDir: %v", err)
	}
	if len(s.pages) != 1 {
		t.Fatalf("expected 1 page, got %d", len(s.pages))
	}
	page := s.pages[0]

	cases := []struct {
		name string
		data map[string]any
		want string
	}{
		{
			name: "StepAccount",
			data: map[string]any{"ActiveStep": "StepAccount", "StepProps": map[string]any{"Email": "dev@krewire.com"}},
			want: `Account:dev@krewire.com`,
		},
		{
			name: "StepReview",
			data: map[string]any{"ActiveStep": "StepReview", "StepProps": map[string]any{"Summary": "All set"}},
			want: `Review:All set`,
		},
		{
			name: "fallback when empty",
			data: map[string]any{"ActiveStep": "", "StepProps": map[string]any{}},
			want: `Select a step`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			page.Data = tc.data
			html, err := s.renderPage(page)
			if err != nil {
				t.Fatalf("renderPage: %v", err)
			}
			if !strings.Contains(html, tc.want) {
				t.Fatalf("got %s, want %q", html, tc.want)
			}
		})
	}
}
