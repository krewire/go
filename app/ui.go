package app

import (
	"context"
	"io/fs"

	"github.com/krewire/ui/web/node"
	"pkg.krewire.com/go/app/view"
	"pkg.krewire.com/go/web/server/ssg"
)

// MountSite loads a .kiw site from root and mounts it as the application's UI fallback handler.
func (a *Application) MountSite(root string) (*ssg.Site, error) {
	return view.MountSite(a.kernel.Router, root)
}

// ServeStaticDir mounts a plain directory of static assets under prefix without vendor lock-in.
func (a *Application) ServeStaticDir(prefix, dir string) *Application {
	view.ServeStaticDir(a.kernel.Router, prefix, dir)
	return a
}

// ServeStaticFS mounts an fs.FS of static assets under prefix without vendor lock-in.
func (a *Application) ServeStaticFS(prefix string, fsys fs.FS) *Application {
	view.ServeStaticFS(a.kernel.Router, prefix, fsys)
	return a
}

// BuildSite compiles a .kiw site from root into static artifacts in outDir.
func BuildSite(root, outDir string) ([]string, error) {
	return view.BuildSite(root, outDir)
}

// RenderNode renders a Krewire UI node tree into HTML.
func RenderNode(ctx context.Context, n node.Node) (string, error) {
	return view.RenderNode(ctx, n)
}
