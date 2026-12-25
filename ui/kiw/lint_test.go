package kiw

import (
	"strings"
	"testing"
)

func TestLintQualityAndTagBalance(t *testing.T) {
	src := `---
title: Demo
---
<if={ok}>
  <img src="/a.png">
  <button>Go</button>
  <div id="dup">1</div>
  <div id="dup">2</div>
</for>
`
	errs := Lint("demo.kiw", src)
	if len(errs) == 0 {
		t.Fatalf("expected tag balance error for mismatched <if> / </for>")
	}

	warns := LintQuality("demo.kiw", src)
	want := []string{"KIW-A11Y-001", "KIW-HTML-001", "KIW-HTML-002"}
	for _, code := range want {
		found := false
		for _, w := range warns {
			if strings.Contains(w.Message, code) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected %s in LintQuality diagnostics, got %+v", code, warns)
		}
	}

	clean := `<if={ok}><for item in={items}><img src="/a.png" alt="Logo"><button type="button">OK</button></for></if>`
	if got := Lint("clean.kiw", clean); len(got) != 0 {
		t.Fatalf("expected 0 errors on clean template, got %+v", got)
	}
	if got := LintQuality("clean.kiw", clean); len(got) != 0 {
		t.Fatalf("expected 0 quality warnings on clean template, got %+v", got)
	}
}
