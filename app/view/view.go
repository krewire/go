// Package view is the Layer 4 application runtime presentation adapter inside
// pkg.krewire.com/go/app. It composes the standalone Layer 5 libraries
// github.com/krewire/ui/web, pkg.krewire.com/go/web, and github.com/krewire/ui/tui
// into multi-engine View/Renderer orchestration, SSR bridges, CSRF injection,
// and static/SSG HTTP mounting.
package view

import (
	"context"
	"io/fs"
	"net/http"
	"strings"

	"github.com/krewire/ui/kiw"
	"github.com/krewire/ui/web/components"
	"github.com/krewire/ui/web/node"
	"pkg.krewire.com/go/web/router"
	"pkg.krewire.com/go/web/server"
	"pkg.krewire.com/go/web/server/ssg"
)

// MountSite loads a .kiw site from root and mounts it as the router's fallback handler.
func MountSite(r *router.Router, root string) (*ssg.Site, error) {
	site, err := ssg.LoadFromDir(root)
	if err != nil {
		return nil, err
	}
	h := site.Handler()
	r.Fallback(func(w http.ResponseWriter, req *http.Request, _ router.Params) {
		h.ServeHTTP(w, req)
	})
	return site, nil
}

// ServeStaticDir mounts a directory of static assets under prefix.
func ServeStaticDir(r *router.Router, prefix, dir string) {
	r.Static(prefix, dir)
}

// ServeStaticFS mounts an fs.FS of static assets under prefix.
func ServeStaticFS(r *router.Router, prefix string, fsys fs.FS) {
	r.StaticFS(prefix, fsys)
}

// BuildSite compiles a .kiw site from root into bundled static artifacts in outDir.
func BuildSite(root, outDir string) ([]string, error) {
	site, err := ssg.LoadFromDir(root)
	if err != nil {
		return nil, err
	}
	site.WithBundle(true)
	written, err := site.Build(outDir)
	if err != nil {
		return nil, err
	}
	bundled := site.WriteBundleAssets(outDir)
	return append(written, bundled...), nil
}

// RenderNode renders a Krewire UI node tree into HTML.
func RenderNode(ctx context.Context, n node.Node) (string, error) {
	return node.RenderToString(ctx, n)
}

// RegisterViews registers the built-in Krewire UI component catalog and any
// custom *.kiw files from fsys on a, serving their collected styles at
// /assets/style.css. Custom views with the same name override built-in ones.
func RegisterViews(a *web.App, fsys fs.FS) error {
	var css strings.Builder
	if err := registerKiwFS(a, components.FS, &css); err != nil {
		return err
	}
	if fsys != nil {
		if err := registerKiwFS(a, fsys, &css); err != nil {
			return err
		}
	}
	a.Asset("assets/style.css", css.String())
	return nil
}

func registerKiwFS(a *web.App, fsys fs.FS, css *strings.Builder) error {
	names, err := fs.Glob(fsys, "*.kiw")
	if err != nil {
		return err
	}
	for _, name := range names {
		src, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		mod, err := kiw.ParseKiw(string(src))
		if err != nil {
			return err
		}
		style := strings.Join(mod.Styles, "\n")
		if style != "" {
			css.WriteString(style)
			css.WriteByte('\n')
		}
		a.Component(ssg.Component{
			Name:  strings.TrimSuffix(name, ".kiw"),
			Body:  mod.Body,
			Style: style,
		})
	}
	return nil
}
