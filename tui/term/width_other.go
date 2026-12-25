//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd

package term

import (
	"os"
	"strconv"
)

// TerminalWidth returns the visual column width from COLUMNS, falling back to 80.
func TerminalWidth(_ *os.File) int {
	if cols := os.Getenv("COLUMNS"); cols != "" {
		if n, err := strconv.Atoi(cols); err == nil && n > 0 {
			if n < 40 {
				return 40
			}
			return n
		}
	}
	return 80
}

// Width returns the visual column width of the terminal output stream.
func (t *Terminal) Width() int {
	return TerminalWidth(nil)
}
