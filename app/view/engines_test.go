package view_test

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/krewire/ui/tui"
	"github.com/krewire/ui/tui/core/prompt"
	"github.com/krewire/ui/web/node"
	appui "pkg.krewire.com/go/app/view"
)

func TestDetectEngineAllSupportedExtensions(t *testing.T) {
	cases := map[string]string{
		"home.kiw":                   "kiw",
		"dashboard.go":               "go",
		"docs/intro.md":              "md",
		"docs/guide.markdown":        "md",
		"Card.vue":                   "vue",
		"Hero.jsx":                   "jsx",
		"Page.tsx":                   "tsx",
		"Landing.astro":              "astro",
		"Counter.svelte":             "svelte",
		"pages/home.blade.php":       "blade",
		"Counter.livewire.php":       "livewire",
		"Counter.livewire.blade.php": "livewire",
		"plain":                      "",
	}
	for name, want := range cases {
		if got := appui.DetectEngine(name); got != want {
			t.Errorf("DetectEngine(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestMultiEngineRendererRegistry(t *testing.T) {
	fsys := fstest.MapFS{
		"welcome.kiw":   {Data: []byte("<h1>Hello {{.User}}</h1>")},
		"docs/intro.md": {Data: []byte("# Welcome\n\nHello **Krewire**.")},
	}

	reg := appui.NewRendererRegistry()
	appui.RegisterDefaultEngines(reg, fsys)

	// Register a Flutter-style Go UI component (.go)
	if r, ok := reg.Resolve("go"); ok {
		if goUI, ok := r.(*appui.GoUIRenderer); ok {
			goUI.Register("widgets/badge.go", func(data any) node.Node {
				props, _ := data.(map[string]any)
				label, _ := props["label"].(string)
				return node.Badge(node.BadgeProps{Variant: "primary"}, node.Text(label))
			})
		}
	}

	ctx := context.Background()

	// 1. .kiw (auto-detected)
	kiwRes, err := reg.Render(ctx, appui.View{Name: "welcome.kiw", Data: map[string]string{"User": "Ada"}})
	if err != nil || !strings.Contains(kiwRes.HTML, "Hello Ada") {
		t.Fatalf(".kiw render = (%+v, %v)", kiwRes, err)
	}

	// 2. .go (Flutter-style Go UI, registered component)
	goRes, err := reg.Render(ctx, appui.View{Name: "widgets/badge.go", Props: map[string]any{"label": "Ready"}})
	if err != nil || !strings.Contains(goRes.HTML, "Ready") {
		t.Fatalf(".go render = (%+v, %v)", goRes, err)
	}

	// 3. .md (Markdown from fs.FS)
	mdRes, err := reg.Render(ctx, appui.View{Name: "docs/intro.md"})
	if err != nil || !strings.Contains(mdRes.HTML, "<strong>Krewire</strong>") {
		t.Fatalf(".md render = (%+v, %v)", mdRes, err)
	}

	// 4. .vue, .jsx, .tsx, .astro, .svelte, .blade.php (island adapters with extension auto-detection)
	for _, tc := range []struct {
		name   string
		engine string
	}{
		{"components/Card.vue", "vue"},
		{"components/Hero.jsx", "jsx"},
		{"pages/Dashboard.tsx", "tsx"},
		{"pages/Landing.astro", "astro"},
		{"components/Counter.svelte", "svelte"},
		{"pages/welcome.blade.php", "blade"},
	} {
		res, err := reg.Render(ctx, appui.View{
			Name:     tc.name,
			Props:    map[string]any{"title": "Hi"},
			Refresh:  appui.RefreshPartial,
			Fragment: "slot-1",
		})
		if err != nil {
			t.Fatalf("%s render error: %v", tc.name, err)
		}
		if !strings.Contains(res.HTML, `data-engine="`+tc.engine+`"`) || !strings.Contains(res.HTML, `data-component="`+tc.name+`"`) {
			t.Fatalf("%s unexpected HTML: %s", tc.name, res.HTML)
		}
	}

	// 5. Laravel Livewire (.livewire.php / .livewire.blade.php) snapshot envelope
	lwRes, err := reg.Render(ctx, appui.View{
		Name:    "components/Counter.livewire.blade.php",
		Props:   map[string]any{"count": 5},
		Refresh: appui.RefreshPartial,
		Meta:    map[string]string{"wire_id": "counter-1"},
	})
	if err != nil {
		t.Fatalf("livewire render error: %v", err)
	}
	for _, want := range []string{`wire:id="counter-1"`, `wire:snapshot=`, `data-engine="livewire"`, `count`} {
		if !strings.Contains(lwRes.HTML, want) {
			t.Fatalf("livewire HTML missing %q: %s", want, lwRes.HTML)
		}
	}

	// 6. Terminal UI (.tui) reusing go/tui.Result and go/tui/core/prompt.Card
	resTUI, err := reg.Render(ctx, appui.View{Name: "status.tui", Data: tui.ResultOK(map[string]string{"state": "ready"})})
	if err != nil || !strings.Contains(resTUI.HTML, `"ready"`) {
		t.Fatalf(".tui tui.Result render = (%+v, %v)", resTUI, err)
	}
	cardTUI, err := reg.Render(ctx, appui.View{Name: "cards.tui", Data: []prompt.Card{{Label: "Nodes", Value: "12"}}})
	if err != nil || !strings.Contains(cardTUI.HTML, "Nodes") || !strings.Contains(cardTUI.HTML, "12") {
		t.Fatalf(".tui prompt.Card render = (%+v, %v)", cardTUI, err)
	}
}
