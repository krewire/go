package ts

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTranspile_TypeScriptConstructs(t *testing.T) {
	src := `import type { VisualEffectsOptions } from "./effects.ts";
import { computeCardPointerMetrics, type PointerCoords } from "./effects.ts";

export interface CourseStats {
  courses: number;
  lessons: number;
}

export type ThemeMode = "light" | "dark";

declare const window: Window;

export const enum Status {
  Draft,
  Published = "published",
}

const DEFAULT_LIMIT: number = 10;
let initialized!: boolean;

class Counter<T extends { id: string }> implements CourseStats {
  public courses: number = 0;
  private readonly lessons?: number;

  public increment(step: number, label?: string): number {
    const el = document.getElementById("count") as HTMLElement | null;
    const set = new Set<string>();
    set.add(label!);
    const val = (step < 5 && step > 0) ? step : 1;
    if (el) {
      el.textContent = String(val);
    }
    return this.courses + val;
  }
}

export const formatRate = <T>(val: T, suffix = "%"): string => {
  return String(val) + suffix;
};
`
	js := Transpile(src)

	forbidden := []string{
		"import type",
		"type PointerCoords",
		"interface CourseStats",
		"type ThemeMode",
		"declare const",
		"as HTMLElement",
		"Set<string>",
		"implements CourseStats",
		": number",
		": string",
		": boolean",
		"<T>",
		"<T extends",
	}
	for _, f := range forbidden {
		if strings.Contains(js, f) {
			t.Errorf("transpiled JS still contains TypeScript construct %q:\n%s", f, js)
		}
	}

	required := []string{
		`from "./effects.js"`,
		"const Status = { Draft: 0, Published: \"published\" };",
		"const DEFAULT_LIMIT = 10;",
		"let initialized;",
		"class Counter {",
		"increment(step, label) {",
		"const set = new Set();",
		"set.add(label);",
		"const val = (step < 5 && step > 0) ? step : 1;",
		`export const formatRate = (val, suffix = "%") => {`,
	}
	for _, r := range required {
		if !strings.Contains(js, r) {
			t.Errorf("transpiled JS missing %q:\n%s", r, js)
		}
	}

	assertValidJS(t, js)
}

func TestTranspile_RealEffectsModule(t *testing.T) {
	effectsPath := filepath.Join("..", "..", "..", "ts", "ui", "runtime", "src", "effects.ts")
	raw, err := os.ReadFile(effectsPath)
	if err != nil {
		t.Skipf("effects.ts not available in standalone test: %v", err)
	}
	js := Transpile(string(raw))
	assertValidJS(t, js)
}

func assertValidJS(t *testing.T, js string) {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		return
	}
	tmp := filepath.Join(t.TempDir(), "check.mjs")
	if err := os.WriteFile(tmp, []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", "--check", tmp)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("node --check failed: %v\n%s\n--- Generated JS ---\n%s", err, out, js)
	}
}
