package hermetic

import (
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"fmt"
	"os"
	"strings"
)

// Linkage describes how a binary links at run time.
type Linkage struct {
	Format    string   // elf, macho, pe
	Interp    string   // ELF program interpreter (dynamic loader), if any
	Libraries []string // imported shared libraries
}

// Inspect reads the linkage of the binary at path using debug/elf,
// debug/macho, or debug/pe.
func Inspect(path string) (Linkage, error) {
	f, err := os.Open(path)
	if err != nil {
		return Linkage{}, err
	}
	defer f.Close()
	if ef, err := elf.NewFile(f); err == nil {
		l := Linkage{Format: "elf"}
		for _, p := range ef.Progs {
			if p.Type == elf.PT_INTERP {
				buf := make([]byte, p.Filesz)
				if _, err := p.ReadAt(buf, 0); err == nil {
					l.Interp = strings.TrimRight(string(buf), "\x00")
				}
			}
		}
		l.Libraries, _ = ef.ImportedLibraries()
		return l, nil
	}
	if mf, err := macho.NewFile(f); err == nil {
		libs, _ := mf.ImportedLibraries()
		return Linkage{Format: "macho", Libraries: libs}, nil
	}
	if pf, err := pe.NewFile(f); err == nil {
		libs, _ := pf.ImportedLibraries()
		return Linkage{Format: "pe", Libraries: libs}, nil
	}
	return Linkage{}, fmt.Errorf("hermetic: %s: unknown executable format", path)
}

// CheckStatic verifies the binary has no dependency outside the operating
// system. ELF (Linux) binaries must be fully static: no program interpreter
// and no DT_NEEDED entries ("ldd clean"). macOS forbids static binaries, so
// Mach-O may import only /usr/lib/ and /System/Library/ libraries; PE may
// import only DLLs (all Go imports are Windows system DLLs).
func CheckStatic(path string) error {
	l, err := Inspect(path)
	if err != nil {
		return err
	}
	switch l.Format {
	case "elf":
		if l.Interp != "" || len(l.Libraries) > 0 {
			return fmt.Errorf("hermetic: %s is dynamically linked (interp %q, libs %v)", path, l.Interp, l.Libraries)
		}
	case "macho":
		for _, lib := range l.Libraries {
			if !strings.HasPrefix(lib, "/usr/lib/") && !strings.HasPrefix(lib, "/System/Library/") {
				return fmt.Errorf("hermetic: %s links non-system library %s", path, lib)
			}
		}
	case "pe":
		for _, lib := range l.Libraries {
			if !strings.HasSuffix(strings.ToLower(strings.SplitN(lib, ":", 2)[0]), ".dll") {
				return fmt.Errorf("hermetic: %s imports %s", path, lib)
			}
		}
	}
	return nil
}
