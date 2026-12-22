// Command srcbundle builds the Krewire Core source distribution: a single,
// reproducible tar.gz that contains every repository the Core go.work
// workspace references, laid out at the paths go.work expects.
//
// Contract (see docs/foundation/release-and-compatibility.md, "Source
// distribution contract"): the archive is workspace-complete. Extracting it
// yields
//
//	krewire-<version>/
//	  SOURCE-WORKSPACE.json   repositories, commits, and workspace members
//	  krewire/                github.com/krewire/go at the release commit
//
// so krewire/go.work resolves every "use" entry without network access to
// sibling repositories. Only committed content is bundled (git archive), every
// header is normalized (mtime = SOURCE_DATE_EPOCH, uid/gid 0, no user names),
// and gzip carries no name or timestamp, so the same inputs produce
// byte-identical output. The former hub and ui sibling repositories were
// absorbed into krewire/go, so release builds pass a single -repo; additional
// -repo flags remain supported for workspaces that reference sibling checkouts.
//
// The tool is standalone (GOWORK=off, stdlib only) and is not a member of the
// Core workspace.
//
// Usage:
//
//	srcbundle -version v0.3.0 -epoch 1764547200 -out dist/krewire-v0.3.0-source.tar.gz \
//	    -repo krewire=.
//
// The first -repo is the primary repository; its go.work is validated.
package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"sort"
	"strings"
	"time"
)

// Repo is one repository included in the bundle.
type Repo struct {
	Name   string `json:"name"`             // directory name inside the bundle
	Dir    string `json:"-"`                // local checkout
	Ref    string `json:"-"`                // revision to archive (default HEAD)
	Commit string `json:"commit"`           // resolved full commit id
	Remote string `json:"remote,omitempty"` // origin URL, credentials stripped
}

// Manifest is written to SOURCE-WORKSPACE.json at the bundle root.
type Manifest struct {
	Schema       string   `json:"schema"`
	Version      string   `json:"version"`
	Contract     string   `json:"contract"`
	Primary      string   `json:"primary"`
	Repositories []Repo   `json:"repositories"`
	Workspace    []string `json:"workspace_members"`
}

// ManifestSchema identifies the SOURCE-WORKSPACE.json format.
const ManifestSchema = "krewire.source-workspace/v1"

type repoFlags []Repo

func (r *repoFlags) String() string { return fmt.Sprint(*r) }

func (r *repoFlags) Set(v string) error {
	name, dir, ok := strings.Cut(v, "=")
	if !ok || name == "" || dir == "" || strings.ContainsAny(name, `/\.`) {
		return fmt.Errorf("want name=dir[@ref], got %q", v)
	}
	ref := "HEAD"
	if d, rf, ok := strings.Cut(dir, "@"); ok {
		dir, ref = d, rf
	}
	*r = append(*r, Repo{Name: name, Dir: dir, Ref: ref})
	return nil
}

func main() {
	var (
		repos   repoFlags
		version = flag.String("version", "", "release version (required)")
		epoch   = flag.Int64("epoch", -1, "SOURCE_DATE_EPOCH for every entry (required)")
		out     = flag.String("out", "", "output .tar.gz path (required)")
	)
	flag.Var(&repos, "repo", "name=dir[@ref]; repeat, primary first")
	flag.Parse()
	if *version == "" || *epoch < 0 || *out == "" || len(repos) == 0 {
		flag.Usage()
		os.Exit(2)
	}
	m, err := Build(*out, *version, time.Unix(*epoch, 0).UTC(), repos)
	if err != nil {
		fmt.Fprintln(os.Stderr, "srcbundle:", err)
		os.Exit(1)
	}
	for _, r := range m.Repositories {
		fmt.Printf("bundled %s @ %s\n", r.Name, r.Commit)
	}
}

// Build writes the bundle to out and returns its manifest. On error the
// output file is removed.
func Build(out, version string, mtime time.Time, repos []Repo) (m Manifest, err error) {
	f, err := os.Create(out)
	if err != nil {
		return m, err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(out)
		}
	}()
	return Write(f, version, mtime, repos)
}

// Write streams the bundle to w.
func Write(w io.Writer, version string, mtime time.Time, repos []Repo) (Manifest, error) {
	root := "krewire-" + version
	m := Manifest{Schema: ManifestSchema, Version: version, Contract: "workspace-complete", Primary: repos[0].Name}
	seen := map[string]bool{}
	type archived struct {
		repo Repo
		data []byte
	}
	var parts []archived
	for _, r := range repos {
		if seen[r.Name] {
			return m, fmt.Errorf("duplicate repository name %q", r.Name)
		}
		seen[r.Name] = true
		commit, err := git(r.Dir, "rev-parse", "--verify", r.Ref+"^{commit}")
		if err != nil {
			return m, fmt.Errorf("%s: resolve %s: %w", r.Name, r.Ref, err)
		}
		r.Commit = strings.TrimSpace(string(commit))
		if url, err := git(r.Dir, "remote", "get-url", "origin"); err == nil {
			r.Remote = stripCredentials(strings.TrimSpace(string(url)))
		}
		data, err := git(r.Dir, "archive", "--format=tar", r.Commit)
		if err != nil {
			return m, fmt.Errorf("%s: git archive: %w", r.Name, err)
		}
		m.Repositories = append(m.Repositories, r)
		parts = append(parts, archived{r, data})
	}

	// Index bundled files so every workspace member can be checked.
	files := map[string]bool{}
	var primaryWork []byte
	for _, p := range parts {
		tr := tar.NewReader(bytes.NewReader(p.data))
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return m, fmt.Errorf("%s: read archive: %w", p.repo.Name, err)
			}
			name := path.Join(p.repo.Name, h.Name)
			files[name] = true
			if p.repo.Name == m.Primary && h.Name == "go.work" {
				if primaryWork, err = io.ReadAll(tr); err != nil {
					return m, err
				}
			}
		}
	}
	if primaryWork == nil {
		return m, fmt.Errorf("%s: go.work not found in archive", m.Primary)
	}
	uses, err := WorkUses(primaryWork)
	if err != nil {
		return m, err
	}
	var missing []string
	for _, u := range uses {
		member := path.Join(m.Primary, u)
		if strings.HasPrefix(member, "..") {
			return m, fmt.Errorf("go.work member %q escapes the bundle root", u)
		}
		m.Workspace = append(m.Workspace, member)
		if !files[path.Join(member, "go.mod")] {
			missing = append(missing, member)
		}
	}
	if len(missing) > 0 {
		return m, fmt.Errorf("go.work members not present in bundle (add the repository with -repo): %s",
			strings.Join(missing, ", "))
	}

	gz := gzip.NewWriter(w) // zero header: no name, no mtime
	tw := tar.NewWriter(gz)
	manifest, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return m, err
	}
	manifest = append(manifest, '\n')
	if err := writeDir(tw, root+"/", mtime); err != nil {
		return m, err
	}
	if err := writeFile(tw, root+"/SOURCE-WORKSPACE.json", manifest, mtime); err != nil {
		return m, err
	}
	for _, p := range parts {
		if err := writeDir(tw, root+"/"+p.repo.Name+"/", mtime); err != nil {
			return m, err
		}
		if err := copyArchive(tw, p.data, root+"/"+p.repo.Name+"/", mtime); err != nil {
			return m, fmt.Errorf("%s: %w", p.repo.Name, err)
		}
	}
	if err := tw.Close(); err != nil {
		return m, err
	}
	return m, gz.Close()
}

func copyArchive(tw *tar.Writer, data []byte, prefix string, mtime time.Time) error {
	tr := tar.NewReader(bytes.NewReader(data))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag == tar.TypeXGlobalHeader { // git's commit-id comment
			continue
		}
		nh := &tar.Header{
			Typeflag: h.Typeflag,
			Name:     prefix + h.Name,
			Linkname: h.Linkname,
			Size:     h.Size,
			Mode:     h.Mode & 0o777,
			ModTime:  mtime,
			Format:   tar.FormatPAX,
		}
		if err := tw.WriteHeader(nh); err != nil {
			return err
		}
		if _, err := io.Copy(tw, tr); err != nil {
			return err
		}
	}
}

func writeDir(tw *tar.Writer, name string, mtime time.Time) error {
	return tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: name, Mode: 0o755, ModTime: mtime, Format: tar.FormatPAX})
}

func writeFile(tw *tar.Writer, name string, data []byte, mtime time.Time) error {
	if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: 0o644, Size: int64(len(data)), ModTime: mtime, Format: tar.FormatPAX}); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}

// WorkUses returns the sorted, cleaned directories named by "use" directives
// in a go.work file.
func WorkUses(work []byte) ([]string, error) {
	var uses []string
	inBlock := false
	sc := bufio.NewScanner(bytes.NewReader(work))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if i := strings.Index(line, "//"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		switch {
		case line == "":
		case inBlock && line == ")":
			inBlock = false
		case inBlock:
			uses = append(uses, path.Clean(strings.Trim(line, `"`)))
		case line == "use (":
			inBlock = true
		case strings.HasPrefix(line, "use "):
			uses = append(uses, path.Clean(strings.Trim(strings.TrimSpace(line[4:]), `"`)))
		}
	}
	if inBlock {
		return nil, errors.New("go.work: unterminated use block")
	}
	sort.Strings(uses)
	return uses, sc.Err()
}

func stripCredentials(u string) string {
	if scheme, rest, ok := strings.Cut(u, "://"); ok {
		if at := strings.LastIndex(rest, "@"); at >= 0 && at < strings.IndexByte(rest+"/", '/') {
			rest = rest[at+1:]
		}
		return scheme + "://" + rest
	}
	return u
}

func git(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
