// Package pages provides built-in, overridable system pages (401, 403, 404,
// 419, 429, 500, 503, and redirect) for Krewire web applications and sites.
package pages

import (
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

//go:embed *.kiw
var FS embed.FS

// StatusPage describes metadata for a built-in system page.
type StatusPage struct {
	Code           int
	Key            string
	Badge          string
	Title          string
	Message        string
	PrimaryLabel   string
	PrimaryHref    string
	SecondaryLabel string
	SecondaryHref  string
}

var catalog = map[string]StatusPage{
	"401": {
		Code:           401,
		Key:            "401",
		Badge:          "ERROR 401",
		Title:          "Unauthorized",
		Message:        "Please sign in to access this page.",
		PrimaryLabel:   "Sign In",
		PrimaryHref:    "/login",
		SecondaryLabel: "Back to Home",
		SecondaryHref:  "/",
	},
	"403": {
		Code:         403,
		Key:          "403",
		Badge:        "ERROR 403",
		Title:        "Forbidden",
		Message:      "You do not have permission to view this page.",
		PrimaryLabel: "Back to Home",
		PrimaryHref:  "/",
	},
	"404": {
		Code:         404,
		Key:          "404",
		Badge:        "ERROR 404",
		Title:        "Page Not Found",
		Message:      "The page you requested does not exist or has been moved.",
		PrimaryLabel: "Back to Home",
		PrimaryHref:  "/",
	},
	"419": {
		Code:           419,
		Key:            "419",
		Badge:          "ERROR 419",
		Title:          "Page Expired",
		Message:        "Your session or security token has expired. Refresh the page and try again.",
		PrimaryLabel:   "Refresh Page",
		PrimaryHref:    "",
		SecondaryLabel: "Back to Home",
		SecondaryHref:  "/",
	},
	"429": {
		Code:         429,
		Key:          "429",
		Badge:        "ERROR 429",
		Title:        "Too Many Requests",
		Message:      "You have made too many requests in a short time. Please wait a moment and try again.",
		PrimaryLabel: "Back to Home",
		PrimaryHref:  "/",
	},
	"500": {
		Code:         500,
		Key:          "500",
		Badge:        "ERROR 500",
		Title:        "Something Went Wrong",
		Message:      "An unexpected error occurred on the server. Please try again shortly.",
		PrimaryLabel: "Back to Home",
		PrimaryHref:  "/",
	},
	"503": {
		Code:         503,
		Key:          "503",
		Badge:        "ERROR 503",
		Title:        "Service Unavailable",
		Message:      "The service is temporarily unavailable for maintenance. Please check back shortly.",
		PrimaryLabel: "Back to Home",
		PrimaryHref:  "/",
	},
	"redirect": {
		Code:         302,
		Key:          "redirect",
		Badge:        "REDIRECTING",
		Title:        "Taking You There",
		Message:      "If your browser does not redirect automatically, use the link below.",
		PrimaryLabel: "Continue",
		PrimaryHref:  "/",
	},
}

// Names returns all built-in system page keys in sorted order.
func Names() []string {
	out := make([]string, 0, len(catalog))
	for k := range catalog {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Lookup returns the metadata for a built-in system page key.
func Lookup(key string) (StatusPage, bool) {
	k := strings.TrimSuffix(strings.TrimSpace(strings.ToLower(key)), ".kiw")
	p, ok := catalog[k]
	return p, ok
}

// Load reads a system page template by key, checking each override filesystem
// first (at "<key>.kiw" or "pages/<key>.kiw") before falling back to the
// built-in embedded page.
func Load(key string, overrides ...fs.FS) (string, error) {
	k := strings.TrimSuffix(strings.TrimSpace(strings.ToLower(key)), ".kiw")
	if k == "" {
		return "", fmt.Errorf("ui/pages: empty page key")
	}
	candidates := []string{k + ".kiw", "pages/" + k + ".kiw", "views/pages/" + k + ".kiw"}
	for _, fsys := range overrides {
		if fsys == nil {
			continue
		}
		for _, name := range candidates {
			if data, err := fs.ReadFile(fsys, name); err == nil {
				return string(data), nil
			}
		}
	}
	data, err := fs.ReadFile(FS, k+".kiw")
	if err != nil {
		return "", fmt.Errorf("ui/pages: unknown system page %q: %w", key, err)
	}
	return string(data), nil
}
