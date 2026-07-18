package ui

import (
	"github.com/muesli/termenv"

	"github.com/hwasub/neoask/internal/platform"
)

// ColorEnabled resolves the effective color switch from the ui.color config
// setting, the NO_COLOR convention, and TTY state. An explicit "always"
// overrides NO_COLOR; "auto" (or empty) follows the terminal.
func ColorEnabled(setting string, env platform.MapEnv, isTTY bool) bool {
	switch setting {
	case "never":
		return false
	case "always":
		return true
	}
	if noColor(env) {
		return false
	}
	return isTTY
}

// ColorProfileOverride reports whether the lipgloss color profile must be
// forced, and to what. When ok is false the library's own detection applies.
func ColorProfileOverride(setting string, env platform.MapEnv) (profile termenv.Profile, ok bool) {
	switch setting {
	case "never":
		return termenv.Ascii, true
	case "always":
		return termenv.ANSI256, true
	}
	if noColor(env) {
		return termenv.Ascii, true
	}
	return 0, false
}

// noColor follows no-color.org: set and non-empty disables color.
func noColor(env platform.MapEnv) bool {
	value, ok := env.Lookup("NO_COLOR")
	return ok && value != ""
}
