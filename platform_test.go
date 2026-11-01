package cloud_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func repoDir(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "cloud", "go.mod")); err == nil {
		return filepath.Join(dir, "cloud")
	}
	return dir
}

// Verify pure Go execution without CGO dependencies.
func TestPlatform_PureGo(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping pure Go check in short mode")
	}
	cmd := exec.Command("go", "build", "-o", filepath.Join(t.TempDir(), "server"), "./cmd/krewire-cloud-server")
	cmd.Dir = repoDir(t)
	cmd.Env = append(cmd.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build with CGO_ENABLED=0 failed: %v\nOutput: %s", err, string(out))
	}
}

// Cross-compilation build verification for krewire-cloud-server on Linux, macOS, and Windows.
func TestPlatform_CrossCompileServer(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping cross-compilation in short mode")
	}
	targets := []struct {
		goos   string
		goarch string
	}{
		{"linux", "amd64"},
		{"darwin", "arm64"},
		{"windows", "amd64"},
	}

	for _, tgt := range targets {
		t.Run(tgt.goos+"_"+tgt.goarch, func(t *testing.T) {
			outBin := filepath.Join(t.TempDir(), "krewire-cloud-server-"+tgt.goos+"-"+tgt.goarch)
			cmd := exec.Command("go", "build", "-o", outBin, "./cmd/krewire-cloud-server")
			cmd.Dir = repoDir(t)
			cmd.Env = append(cmd.Environ(), "CGO_ENABLED=0", "GOOS="+tgt.goos, "GOARCH="+tgt.goarch)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("cross-compile server for %s/%s failed: %v\nOutput: %s", tgt.goos, tgt.goarch, err, string(out))
			}
		})
	}
}
