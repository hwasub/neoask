package cli

import (
	"os"
	"strings"

	"github.com/charmbracelet/x/term"
)

// termSize returns the current terminal size of stdout. Wrap so we can
// tweak the source without churning import lines.
func termSize() (int, int, error) {
	return term.GetSize(os.Stdout.Fd())
}

func envMap() map[string]string {
	out := make(map[string]string, 32)
	for _, kv := range os.Environ() {
		eq := strings.IndexByte(kv, '=')
		if eq <= 0 {
			continue
		}
		out[kv[:eq]] = kv[eq+1:]
	}
	return out
}

// isStdinTTY / isStdoutTTY / isStderrTTY rely on charmbracelet/x/term's
// syscall-based check, which correctly distinguishes interactive terminals
// from character devices like /dev/null (the previous os.ModeCharDevice
// check returned true for /dev/null too).
func isStdinTTY() bool  { return term.IsTerminal(os.Stdin.Fd()) }
func isStdoutTTY() bool { return term.IsTerminal(os.Stdout.Fd()) }
func isStderrTTY() bool { return term.IsTerminal(os.Stderr.Fd()) }

// terminalWidth returns the current terminal width, falling back to 100
// when detection fails (e.g. non-TTY).
func terminalWidth() int {
	if w, _, err := termSize(); err == nil && w > 0 {
		return w
	}
	return 100
}
