package term

import (
	"os"

	"golang.org/x/term"
)

// Width returns the width of the terminal attached to f in columns. It
// returns 0 when f is not a terminal or the width cannot be determined, so
// callers can tell "measured" apart from "assume a default".
func Width(f *os.File) int {
	if f == nil {
		return 0
	}
	width, _, err := term.GetSize(int(f.Fd()))
	if err != nil || width <= 0 {
		return 0
	}
	return width
}
