package builder

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ErrSourceEscapesRoot is returned when a confined build's source tree
// refers to files outside itself.
var ErrSourceEscapesRoot = errors.New("source tree refers to files outside the build directory")

// CheckSourceConfinement verifies that building dir cannot read files
// outside it. `go build` runs on the host as the server user, so for a
// sandboxed (untrusted) tenant a symlink such as main.go -> /etc/shadow, or
// a go.mod `replace example.com/x => ../../other-tenant/x`, would make the
// build read another tenant's sources or host files and leak them through
// the binary or the build log. It rejects:
//
//   - symlinks whose target resolves outside dir
//   - go.mod replace directives with a filesystem path outside dir
//   - go.work files (builds run with GOWORK=off anyway)
func CheckSourceConfinement(dir string) error {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return err
	}
	inside := func(p string) bool {
		rel, err := filepath.Rel(root, p)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
	}
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, err := filepath.EvalSymlinks(path)
			if err != nil {
				return fmt.Errorf("%w: unresolvable symlink %s", ErrSourceEscapesRoot, rel)
			}
			if !inside(target) {
				return fmt.Errorf("%w: symlink %s points outside", ErrSourceEscapesRoot, rel)
			}
		case d.IsDir() && d.Name() == ".krewire" && path != root:
			return fs.SkipDir // build outputs
		case !d.IsDir() && (d.Name() == "go.work" || d.Name() == "go.work.sum"):
			return fmt.Errorf("%w: %s is not allowed in a confined build", ErrSourceEscapesRoot, rel)
		case !d.IsDir() && d.Name() == "go.mod":
			return checkReplaceDirectives(path, inside)
		}
		return nil
	})
}

// checkReplaceDirectives rejects go.mod replace targets that are local
// paths outside the build directory.
func checkReplaceDirectives(gomod string, inside func(string) bool) error {
	f, err := os.Open(gomod)
	if err != nil {
		return err
	}
	defer f.Close()
	dir := filepath.Dir(gomod)
	inBlock := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if i := strings.Index(line, "//"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		switch {
		case line == ")":
			inBlock = false
			continue
		case strings.HasPrefix(line, "replace") && strings.HasSuffix(line, "("):
			inBlock = true
			continue
		case strings.HasPrefix(line, "replace "), strings.HasPrefix(line, "replace\t"):
			line = strings.TrimSpace(line[len("replace"):])
		case !inBlock:
			continue
		}
		_, target, ok := strings.Cut(line, "=>")
		if !ok {
			continue
		}
		fields := strings.Fields(target)
		if len(fields) == 0 {
			continue
		}
		p := strings.Trim(fields[0], `"`)
		// Module paths are not filesystem paths; local replacements start
		// with ./, ../ or /.
		if !(strings.HasPrefix(p, "./") || strings.HasPrefix(p, "../") || filepath.IsAbs(p) || p == "." || p == "..") {
			continue
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p)
		}
		resolved, err := filepath.EvalSymlinks(p)
		if err != nil {
			resolved = filepath.Clean(p)
		}
		if !inside(resolved) {
			return fmt.Errorf("%w: go.mod replaces a module with %s", ErrSourceEscapesRoot, fields[0])
		}
	}
	return sc.Err()
}
