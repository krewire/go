package view_test

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"

	appui "pkg.krewire.com/go/app/view"
)

func TestFrontendAgnosticRendererRegistry(t *testing.T) {
	views := fstest.MapFS{
		"welcome.kiw": {Data: []byte("<h1>Hello {{.User}}</h1>")},
	}
	reg := appui.NewRendererRegistry()
	reg.Register(appui.KiwRenderer{Engine: appui.NewViewEngine(views)})
	reg.Register(appui.RendererFunc{
		EngineName: "react",
		Fn: func(_ context.Context, v appui.View) (appui.RenderResult, error) {
			return appui.RenderResult{
				HTML:        `<div data-react-component="` + v.Name + `"></div>`,
				ContentType: "text/html; charset=utf-8",
				State:       v.Props,
				Refresh:     v.Refresh,
			}, nil
		},
	})

	ctx := context.Background()

	// Native .kiw rendering
	kiwRes, err := reg.Render(ctx, appui.NewView("welcome", map[string]string{"User": "Ada"}))
	if err != nil || !strings.Contains(kiwRes.HTML, "Hello Ada") {
		t.Fatalf("kiw render = %+v, err=%v", kiwRes, err)
	}

	// External React adapter rendering (partial refresh)
	reactView := appui.View{
		Name:     "Dashboard",
		Engine:   "react",
		Props:    map[string]any{"tab": "overview"},
		Refresh:  appui.RefreshPartial,
		Fragment: "main-panel",
	}
	reactRes, err := reg.Render(ctx, reactView)
	if err != nil || !strings.Contains(reactRes.HTML, `data-react-component="Dashboard"`) {
		t.Fatalf("react render = %+v, err=%v", reactRes, err)
	}
	if reactRes.Refresh != appui.RefreshPartial {
		t.Fatalf("expected partial refresh, got %q", reactRes.Refresh)
	}
}
