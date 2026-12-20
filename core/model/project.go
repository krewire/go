package model

import (
	"fmt"
	"regexp"
	"strings"

	"pkg.krewire.com/go/core/errors"
)

// Project describes a Krewire project for validation.
type Project struct {
	Name       string `json:"name"`
	ModulePath string `json:"modulePath"`
}

var nameRe = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
var moduleRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/\-]*$`)

// Validate checks project invariants.
func (p Project) Validate() error {
	if p.Name == "" {
		return errs.UsageError("project name is required")
	}
	if !nameRe.MatchString(p.Name) {
		return errs.UsageError(fmt.Sprintf("invalid project name %q: want kebab-case ^[a-z][a-z0-9-]*$", p.Name))
	}
	if p.ModulePath != "" {
		if !moduleRe.MatchString(p.ModulePath) {
			return errs.UsageError(fmt.Sprintf("invalid module path %q", p.ModulePath))
		}
		if err := validateModulePathSegments(p.ModulePath); err != nil {
			return err
		}
	}
	return nil
}

// validateModulePathSegments rejects module paths whose "/"-separated segments
// are empty or relative ("." / ".."). Without this, a module path such as
// "example.com/../../etc" would traverse outside its intended location if it is
// ever joined to a filesystem path (CWE-22).
func validateModulePathSegments(mp string) error {
	norm := strings.ReplaceAll(mp, "\\", "/")
	if strings.HasPrefix(norm, "/") || strings.HasSuffix(norm, "/") {
		return errs.UsageError(fmt.Sprintf("invalid module path %q: must not start or end with %q", mp, "/"))
	}
	for _, seg := range strings.Split(norm, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return errs.UsageError(fmt.Sprintf("invalid module path %q: empty, %q or %q segment", mp, ".", ".."))
		}
	}
	return nil
}
