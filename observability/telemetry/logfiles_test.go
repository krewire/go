package observe_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	observe "pkg.krewire.com/go/observability/telemetry"
)

func TestWriteListAndReadLogFile(t *testing.T) {
	dir := t.TempDir()
	path, err := observe.WriteLogFile(dir, "log_abc123", "auth", "error", "token validation failed", map[string]any{
		"status": 403,
		"path":   "/login",
	})
	if err != nil {
		t.Fatalf("WriteLogFile: %v", err)
	}
	base := filepath.Base(path)
	if !strings.HasPrefix(base, "krewire_") || !strings.HasSuffix(base, "_log_abc123.log") {
		t.Fatalf("unexpected filename %q", base)
	}

	list, err := observe.ListLogFiles(dir, 10)
	if err != nil {
		t.Fatalf("ListLogFiles: %v", err)
	}
	if len(list) != 1 || list[0].LogID != "log_abc123" {
		t.Fatalf("unexpected list: %+v", list)
	}

	body, err := observe.ReadLogFile(dir, base)
	if err != nil {
		t.Fatalf("ReadLogFile: %v", err)
	}
	if !strings.Contains(body, "log_id=log_abc123") || !strings.Contains(body, "status=403") {
		t.Fatalf("unexpected body: %s", body)
	}

	if _, err := observe.ReadLogFile(dir, "../etc/passwd"); !os.IsNotExist(err) && err != os.ErrInvalid {
		t.Fatalf("expected invalid path error, got %v", err)
	}
}
