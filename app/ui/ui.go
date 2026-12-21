// Package ui composes pkg.krewire.com/go/web/server/ssg and pkg.krewire.com/go/ui/node
// into the Krewire Framework UI layer.
package ui

import (
	"context"
	"io/fs"
	"net/http"

	"pkg.krewire.com/go/ui/node"
	"pkg.krewire.com/go/web/router"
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
