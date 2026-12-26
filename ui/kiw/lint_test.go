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

	clean := `<if={ok}><for item in={items}><Button href="/go">Go</Button><Img src="/x.png" /><A href="https://example.com" target="_blank">Comp</A><img src="/a.png" alt="Logo"><button type="button">OK</button><a href="https://example.com" target="_blank" rel="noopener noreferrer">Ext</a></for></if>`
	if got := Lint("clean.kiw", clean); len(got) != 0 {
		t.Fatalf("expected 0 errors on clean template, got %+v", got)
	}
	if got := LintQuality("clean.kiw", clean); len(got) != 0 {
		t.Fatalf("expected 0 quality warnings on clean template, got %+v", got)
	}
}

func TestLintIgnoresCommentsAndPreservesDeprecationLines(t *testing.T) {
	src := `---
title: Demo
---
<style>
.a {
  color: red;
}
</style>
<!-- <if={ignored}> <img src="/x.png"> {#if legacy} -->
<a href="https://example.com" target="_blank">Unsafe</a>
{#if legacy}
<p>old</p>
{/if}
`
	if errs := Lint("c.kiw", src); len(errs) != 0 {
		t.Fatalf("expected 0 lint errors for commented tags, got %+v", errs)
	}
	warns := LintQuality("c.kiw", src)
	if len(warns) != 1 || !strings.Contains(warns[0].Message, "KIW-SEC-001") {
		t.Fatalf("expected only KIW-SEC-001 warning, got %+v", warns)
	}
	deps := LintDeprecations("c.kiw", src)
	if len(deps) != 2 {
		t.Fatalf("expected 2 deprecation warnings, got %+v", deps)
	}
	if deps[0].Line != 11 || deps[1].Line != 13 {
		t.Errorf("deprecation lines = [%d, %d], want [11, 13]", deps[0].Line, deps[1].Line)
	}
}
