package ts

import (
	"strings"
	"testing"
)

// TestRuntimeInlinesVisualEffects guards the fx behavior splice: the runtime
// must carry the transpiled effects (initPreloader, initVisualEffects) and no
// leftover Go template/concatenation markers from the synced behavior sources.
func TestRuntimeInlinesVisualEffects(t *testing.T) {
	src := Runtime()
	for _, want := range []string{"initPreloader", "function initVisualEffects", "behaviors.fx"} {
		if !strings.Contains(src, want) {
			t.Errorf("Runtime() is missing %q", want)
		}
	}
	for _, marker := range []string{effectsInlineMarker, "tsEffectsInline", "` + ", " + `", "{{", "}}"} {
		if strings.Contains(src, marker) {
			t.Errorf("Runtime() contains leftover template marker %q", marker)
		}
	}
}

// TestBehaviorSourcesHaveNoUnexpandedMarkers checks every registered behavior
// body after loading, so a newly synced file cannot ship a placeholder either.
func TestBehaviorSourcesHaveNoUnexpandedMarkers(t *testing.T) {
	for _, spec := range behaviorRegistry {
		if strings.Contains(spec.body, "tsEffectsInline") || strings.Contains(spec.body, "` + ") || strings.Contains(spec.body, " + `") {
			t.Errorf("behavior %q contains an unexpanded Go splice marker", spec.name)
		}
	}
}
