package starter

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// LintIgnore checks the .gitignore of the project in dir, which must be a git
// repository with nothing committed yet. Every pattern must be anchored with
// a leading "/", and no pattern may match a file or directory of the project:
// git would drop it silently, so the build passes locally and fails in a clean
// clone. Matching is done by git itself.
func LintIgnore(ctx context.Context, dir string) error {
	var problems []error
	body, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		return err
	}
	for i, line := range strings.Split(string(body), "\n") {
		p := strings.TrimSpace(line)
		if p == "" || strings.HasPrefix(p, "#") {
			continue
		}
		if !strings.HasPrefix(strings.TrimPrefix(p, "!"), "/") {
			problems = append(problems, fmt.Errorf(".gitignore:%d: pattern %q is not anchored with a leading /", i+1, p))
		}
	}
	paths, err := tree(dir)
	if err != nil {
		return err
	}
	var in bytes.Buffer
	for _, p := range paths {
		in.WriteString(p + "\n")
	}
	cmd := exec.CommandContext(ctx, "git", "-c", "core.quotePath=false", "check-ignore", "--no-index", "-v", "--stdin")
	cmd.Dir, cmd.Env, cmd.Stdin = dir, gitEnv(), &in
	out, err := cmd.Output()
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) { // 1: nothing is ignored
		return fmt.Errorf("git check-ignore: %w", err)
	}
	for sc := bufio.NewScanner(bytes.NewReader(out)); sc.Scan(); {
		rule, path, _ := strings.Cut(sc.Text(), "\t")
		if parts := strings.SplitN(rule, ":", 3); len(parts) == 3 && !strings.HasPrefix(parts[2], "!") {
			problems = append(problems, fmt.Errorf("%s:%s: pattern %q drops source path %s", parts[0], parts[1], parts[2], path))
		}
	}
	return errors.Join(problems...)
}

// gitEnv isolates git from the user's configuration (a global ignore file or
// hooks would change the result) and from the repository of a calling hook.
func gitEnv() []string {
	env := slices.DeleteFunc(os.Environ(), func(s string) bool { return strings.HasPrefix(s, "GIT_") })
	return append(env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=conformance",
		"GIT_AUTHOR_EMAIL=conformance@example.com", "GIT_COMMITTER_NAME=conformance", "GIT_COMMITTER_EMAIL=conformance@example.com")
}

// tree lists every file, and every directory with a trailing slash, below dir
// except .git.
func tree(dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return err
		}
		if d.Name() == ".git" {
			return filepath.SkipDir
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			rel += "/"
		}
		out = append(out, rel)
		return nil
	})
	return out, err
}

var (
	// secretRe matches the shapes of real credentials.
	secretRe = regexp.MustCompile(`xnd_(production|development|public)_|(SB-)?Mid-(server|client)-[A-Za-z0-9]|\bSK-[A-Za-z0-9]{8}|` +
		`AKIA[0-9A-Z]{16}|-----BEGIN [A-Z ]*PRIVATE KEY|\bgh[pousr]_[A-Za-z0-9]{20}|\bsk_live_|eyJ[A-Za-z0-9_-]{10,}\.`)
	// credentialRe matches the credential variables of .env.example.
	credentialRe = regexp.MustCompile(`(KEY|SECRET|TOKEN|PASSWORD|CLIENT_ID)$`)
)

// LintSecrets fails when a file contains something shaped like a credential,
// or when a credential in .env.example is neither empty nor a sandbox
// placeholder.
func LintSecrets(dir string) error {
	paths, err := tree(dir)
	if err != nil {
		return err
	}
	var problems []error
	for _, p := range paths {
		if strings.HasSuffix(p, "/") || p == "go.sum" {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
		if err != nil {
			return err
		}
		if loc := secretRe.FindIndex(body); loc != nil {
			problems = append(problems, fmt.Errorf("%s:%d looks like a credential", p, 1+bytes.Count(body[:loc[0]], []byte("\n"))))
		}
	}
	example, err := os.ReadFile(filepath.Join(dir, ".env.example"))
	if err != nil {
		return err
	}
	for i, line := range strings.Split(string(example), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && !strings.HasPrefix(key, "#") && credentialRe.MatchString(key) && value != "" && !strings.HasPrefix(value, "sandbox-") {
			problems = append(problems, fmt.Errorf(".env.example:%d: %s must be empty or a sandbox- placeholder", i+1, key))
		}
	}
	return errors.Join(problems...)
}
