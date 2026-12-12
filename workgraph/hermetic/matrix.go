package hermetic

import (
	"context"
	"fmt"
	"path/filepath"
)

// Artifact is one cross-compiled binary.
type Artifact struct {
	Platform
	Path    string
	Result  Result
	Linkage Linkage
}

// ArtifactName returns name_goos_goarch, with .exe on Windows.
func ArtifactName(name string, p Platform) string {
	n := fmt.Sprintf("%s_%s_%s", name, p.GOOS, p.GOARCH)
	if p.GOOS == "windows" {
		n += ".exe"
	}
	return n
}

// BuildMatrix builds s for every platform (Matrix() when platforms is nil)
// into outDir and verifies each binary with CheckStatic, so a release never
// ships a binary with a dependency outside the operating system.
func (b *Builder) BuildMatrix(ctx context.Context, s Spec, outDir, name string, platforms []Platform) ([]Artifact, error) {
	if platforms == nil {
		platforms = Matrix()
	}
	out := make([]Artifact, 0, len(platforms))
	for _, p := range platforms {
		spec := s
		spec.Platform = p
		path := filepath.Join(outDir, ArtifactName(name, p))
		r, err := b.Build(ctx, spec, path)
		if err != nil {
			return out, err
		}
		if err := CheckStatic(path); err != nil {
			return out, err
		}
		l, _ := Inspect(path)
		out = append(out, Artifact{Platform: p, Path: path, Result: r, Linkage: l})
	}
	return out, nil
}
