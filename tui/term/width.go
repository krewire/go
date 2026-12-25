//go:build linux || darwin || freebsd || openbsd || netbsd

package term

import (
	"os"
	"strconv"
	"syscall"
	"unsafe"
)

type winsize struct {
	Row    uint16
	Col    uint16
	Xpixel uint16
	Ypixel uint16
}

// TerminalWidth returns the visual column width for f, checking COLUMNS first,
// then TIOCGWINSZ ioctl on TTY handles, falling back to 80 columns.
func TerminalWidth(f *os.File) int {
	if cols := os.Getenv("COLUMNS"); cols != "" {
		if n, err := strconv.Atoi(cols); err == nil && n > 0 {
			if n < 40 {
				return 40
			}
			return n
		}
	}
	if f != nil && IsTerminal(f) {
		var ws winsize
		_, _, errno := syscall.Syscall(
			syscall.SYS_IOCTL,
			f.Fd(),
			uintptr(syscall.TIOCGWINSZ),
			uintptr(unsafe.Pointer(&ws)),
		)
		if errno == 0 && ws.Col > 0 {
			if int(ws.Col) < 40 {
				return 40
			}
			return int(ws.Col)
		}
	}
	return 80
}

// Width returns the visual column width of the terminal output stream.
func (t *Terminal) Width() int {
	if t != nil {
		if f, ok := t.Out.(*os.File); ok {
			return TerminalWidth(f)
		}
	}
	return TerminalWidth(nil)
}
