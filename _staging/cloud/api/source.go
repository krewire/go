package api

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Errors returned when a deploy request's source_dir cannot be used.
var (
	// ErrSourceDeployDisabled means no source root is configured, so the API
	// refuses every source_dir. The Git webhook is unaffected.
	ErrSourceDeployDisabled = errors.New("source_dir deploys are disabled: CLOUD_SOURCE_ROOT is not configured")
	// ErrSourceOutsideRoot means the resolved path escapes the tenant's
	// directory under the source root.
	ErrSourceOutsideRoot = errors.New("source_dir is outside the tenant source directory")
	// ErrInvalidSourceDir covers empty, malformed, or missing paths.
	ErrInvalidSourceDir = errors.New("invalid source_dir")
)

var tenantDirPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

// resolveSourceDir confines a caller-supplied source_dir to
// <root>/<tenantID>. A relative path is resolved against that directory; an
// absolute path must point inside it. Symlinks are resolved before the
// containment check, so a link that points outside the tenant directory is
// rejected. The returned path is the fully resolved directory.
//
// The check cannot stop a process that can write inside the tenant
// directory from swapping a directory for a symlink after it runs; operators
// must not let untrusted users write under the source root directly.
func resolveSourceDir(root, tenantID, requested string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", ErrSourceDeployDisabled
	}
	if requested == "" {
		return "", fmt.Errorf("%w: source_dir is required", ErrInvalidSourceDir)
	}
	if strings.ContainsRune(requested, 0) {
		return "", fmt.Errorf("%w: contains NUL byte", ErrInvalidSourceDir)
	}
	if hasDotDotElement(requested) {
		return "", fmt.Errorf("%w: path traversal (\"..\") is not allowed", ErrSourceOutsideRoot)
	}
	if !tenantDirPattern.MatchString(tenantID) {
		return "", fmt.Errorf("%w: tenant id %q cannot name a source directory", ErrInvalidSourceDir, tenantID)
	}

	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve source root: %w", err)
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", fmt.Errorf("resolve source root: %w", err)
	}

	realBase, err := filepath.EvalSymlinks(filepath.Join(realRoot, tenantID))
	if err != nil {
		return "", fmt.Errorf("%w: tenant source directory does not exist", ErrInvalidSourceDir)
	}
	if !pathWithin(realRoot, realBase) {
		return "", ErrSourceOutsideRoot
	}

	candidate := filepath.Clean(requested)
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(realBase, candidate)
	}
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		// Do not echo the resolved server path back to the caller.
		return "", fmt.Errorf("%w: directory does not exist", ErrInvalidSourceDir)
	}
	if !pathWithin(realBase, resolved) {
		return "", ErrSourceOutsideRoot
	}
	fi, err := os.Stat(resolved)
	if err != nil || !fi.IsDir() {
		return "", fmt.Errorf("%w: not a directory", ErrInvalidSourceDir)
	}
	return resolved, nil
}

// pathWithin reports whether p is base or a descendant of base. Both paths
// must already be clean, absolute, and symlink-free.
func pathWithin(base, p string) bool {
	rel, err := filepath.Rel(base, p)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func hasDotDotElement(p string) bool {
	for _, part := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == ".." {
			return true
		}
	}
	return false
}
