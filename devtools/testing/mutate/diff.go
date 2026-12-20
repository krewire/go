package mutate

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"pkg.krewire.com/go/devtools/testing/gotest"
)

// DiffScope returns a Config.Scope that selects the lines added or changed
// in dir since the git revision ref (`git diff -U0 ref`), so a pull request
// pays only for the code it touches.
func DiffScope(ctx context.Context, exec gotest.Executor, dir, ref string) (func(string, int) bool, error) {
	if exec == nil {
		exec = gotest.Local{}
	}
	top := exec.Run(ctx, gotest.Command{Dir: dir, Args: []string{"git", "rev-parse", "--show-toplevel"}, Timeout: time.Minute})
	if top.ExitCode != 0 {
		return nil, fmt.Errorf("mutate: git rev-parse failed: %s", tail(top.Output))
	}
	root := strings.TrimSpace(string(top.Output))
	res := exec.Run(ctx, gotest.Command{Dir: dir, Args: []string{"git", "diff", "-U0", "--no-color", ref, "--", "."}, Timeout: time.Minute})
	if res.ExitCode != 0 {
		return nil, fmt.Errorf("mutate: git diff %s failed: %s", ref, tail(res.Output))
	}
	lines := ParseDiff(res.Output, root)
	return func(path string, line int) bool {
		if real, err := filepath.EvalSymlinks(path); err == nil {
			path = real
		}
		return lines[path][line]
	}, nil
}

// ParseDiff maps absolute file paths (root joined with the b/ path, symlinks
// resolved) to the set of new-side line numbers in a unified diff.
func ParseDiff(diff []byte, root string) map[string]map[int]bool {
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	out := map[string]map[int]bool{}
	var cur map[int]bool
	sc := bufio.NewScanner(bytes.NewReader(diff))
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "+++ "):
			cur = nil
			if name, ok := strings.CutPrefix(line, "+++ b/"); ok {
				p := filepath.Join(root, filepath.FromSlash(name))
				cur = map[int]bool{}
				out[p] = cur
			}
		case strings.HasPrefix(line, "@@ ") && cur != nil:
			// @@ -a[,b] +c[,d] @@
			fields := strings.Fields(line)
			if len(fields) < 3 {
				continue
			}
			start, count := hunk(strings.TrimPrefix(fields[2], "+"))
			for i := 0; i < count; i++ {
				cur[start+i] = true
			}
		}
	}
	return out
}

func hunk(s string) (start, count int) {
	a, b, found := strings.Cut(s, ",")
	start, _ = strconv.Atoi(a)
	count = 1
	if found {
		count, _ = strconv.Atoi(b)
	}
	return start, count
}
