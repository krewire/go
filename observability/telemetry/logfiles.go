package observe

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DefaultLogDir returns the configured server log directory (KREWIRE_LOG_DIR),
// defaulting to "storage/logs".
func DefaultLogDir() string {
	if dir := strings.TrimSpace(os.Getenv("KREWIRE_LOG_DIR")); dir != "" {
		return dir
	}
	return filepath.Join("storage", "logs")
}

// NewLogID generates a short, unique hexadecimal log identifier.
func NewLogID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// FormatLogFilename builds the canonical log filename:
// krewire_<timestamps>_<LogID>.log.
func FormatLogFilename(ts time.Time, logID string) string {
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	return fmt.Sprintf("krewire_%s_%s.log", ts.UTC().Format("20060102T150405Z"), sanitizeLogToken(strings.TrimPrefix(logID, "log_")))
}

// LogFileEntry describes a persisted server log file in storage/logs.
type LogFileEntry struct {
	Name    string    `json:"name"`
	LogID   string    `json:"log_id"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mod_time"`
	Preview string    `json:"preview,omitempty"`
}

// WriteLogFile persists a structured server log entry into dir as
// krewire_<timestamps>_<LogID>.log and returns the created file path.
func WriteLogFile(dir, logID, service, level, message string, attrs map[string]any) (string, error) {
	if strings.TrimSpace(dir) == "" {
		dir = DefaultLogDir()
	}
	if strings.TrimSpace(logID) == "" {
		logID = NewLogID()
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	now := time.Now().UTC()
	name := FormatLogFilename(now, logID)
	fullPath := filepath.Join(dir, name)

	var sb strings.Builder
	fmt.Fprintf(&sb, "timestamp=%s\nlog_id=%s\nservice=%s\nlevel=%s\nmessage=%s\n",
		now.Format(time.RFC3339Nano), logID, service, strings.ToUpper(level), RedactString(message))
	if len(attrs) > 0 {
		keys := make([]string, 0, len(attrs))
		for k := range attrs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&sb, "%s=%v\n", k, RedactString(fmt.Sprint(attrs[k])))
		}
	}
	if err := os.WriteFile(fullPath, []byte(sb.String()), 0o640); err != nil {
		return "", err
	}
	return fullPath, nil
}

// ListLogFiles lists krewire_*.log files in dir ordered newest-first.
func ListLogFiles(dir string, limit int) ([]LogFileEntry, error) {
	if strings.TrimSpace(dir) == "" {
		dir = DefaultLogDir()
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []LogFileEntry
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !isSafeLogFilename(name) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, LogFileEntry{
			Name:    name,
			LogID:   extractLogID(name),
			Size:    info.Size(),
			ModTime: info.ModTime().UTC(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ModTime.Equal(out[j].ModTime) {
			return out[i].Name > out[j].Name
		}
		return out[i].ModTime.After(out[j].ModTime)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// ReadLogFile safely reads a single krewire_*.log file from dir.
func ReadLogFile(dir, name string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		dir = DefaultLogDir()
	}
	clean := filepath.Base(strings.TrimSpace(name))
	if clean != name || !isSafeLogFilename(clean) {
		return "", os.ErrInvalid
	}
	b, err := os.ReadFile(filepath.Join(dir, clean))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func isSafeLogFilename(name string) bool {
	return strings.HasPrefix(name, "krewire_") && strings.HasSuffix(name, ".log") && !strings.ContainsAny(name, `/\`)
}

func extractLogID(name string) string {
	trimmed := strings.TrimSuffix(strings.TrimPrefix(name, "krewire_"), ".log")
	if idx := strings.IndexByte(trimmed, '_'); idx >= 0 && idx+1 < len(trimmed) {
		return trimmed[idx+1:]
	}
	return trimmed
}

func sanitizeLogToken(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "unknown"
	}
	return b.String()
}
