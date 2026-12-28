// Package cas is the content-addressable build cache: Merkle input hashing,
// an immutable blob store, and an action cache mapping input keys to output
// digests (architecture.md §4 in docs/foundation/runtime-architecture.md).
//
// It follows the rules of the workgraph result cache: SHA-256 content
// addresses, atomic temp-file + rename writes, checksum-verified entries,
// and failures are never cached.
package cas

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Digest is a lowercase hex SHA-256.
type Digest string

func (d Digest) valid() bool {
	if len(d) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(string(d))
	return err == nil && strings.ToLower(string(d)) == string(d)
}

// ExcludedDirs are never part of an input tree (contracts §5).
var ExcludedDirs = []string{".git", ".krew", ".krewire", "node_modules"}

// HashTree returns the Merkle root of the directory tree at root.
//
//	leaf = SHA-256("blob\x00" mode "\x00" content), mode "x" (executable) or "f"
//	node = SHA-256("tree\x00" Σ kind "\x00" name "\x00" child "\n"), sorted by name
//
// Symlinks and special files are rejected as non-hermetic.
func HashTree(root string) (Digest, error) {
	return hashDir(root, "")
}

// HashPath returns HashTree for a directory or the leaf digest for a
// regular file.
func HashPath(path string) (Digest, error) {
	st, err := os.Lstat(path)
	switch {
	case err != nil:
		return "", err
	case st.IsDir():
		return HashTree(path)
	case st.Mode().IsRegular():
		return hashFile(path)
	}
	return "", fmt.Errorf("cas: %s: non-hermetic input (%s)", path, st.Mode().Type())
}

func hashDir(root, rel string) (Digest, error) {
	entries, err := os.ReadDir(filepath.Join(root, rel))
	if err != nil {
		return "", err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	h := sha256.New()
	io.WriteString(h, "tree\x00")
	for _, e := range entries {
		name := e.Name()
		childRel := filepath.Join(rel, name)
		var kind string
		var child Digest
		switch t := e.Type(); {
		case t.IsDir():
			if excluded(name) {
				continue
			}
			kind = "tree"
			child, err = hashDir(root, childRel)
		case t.IsRegular():
			kind = "blob"
			child, err = hashFile(filepath.Join(root, childRel))
		default:
			return "", fmt.Errorf("cas: %s: non-hermetic input (%s)", filepath.ToSlash(childRel), t)
		}
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s\x00%s\x00%s\n", kind, name, child)
	}
	return Digest(hex.EncodeToString(h.Sum(nil))), nil
}

func excluded(name string) bool {
	for _, x := range ExcludedDirs {
		if name == x {
			return true
		}
	}
	return false
}

// hashFile returns the Merkle leaf digest of a regular file.
func hashFile(path string) (Digest, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	mode := "f"
	if st.Mode()&0o111 != 0 {
		mode = "x"
	}
	h := sha256.New()
	io.WriteString(h, "blob\x00"+mode+"\x00")
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return Digest(hex.EncodeToString(h.Sum(nil))), nil
}

// Key derives an action key from a versioned schema and ordered parts (tree
// roots, argv, sorted environment, toolchain version). Each part is length
// prefixed so no two part lists share an encoding.
func Key(schema string, parts ...string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%d:%s", len(schema), schema)
	for _, p := range parts {
		fmt.Fprintf(h, "%d:%s", len(p), p)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// digestReader returns the plain SHA-256 of r (blob addresses).
func digestReader(r io.Reader) (Digest, int64, error) {
	h := sha256.New()
	n, err := io.Copy(h, r)
	if err != nil {
		return "", n, err
	}
	return Digest(hex.EncodeToString(h.Sum(nil))), n, nil
}
