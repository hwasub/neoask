package ui

import (
	"io"

	"github.com/charmbracelet/colorprofile"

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

// ColorProfile resolves how many colors styled output written to out may use.
// Renderers always emit the full palette; the profile downsamples it.
func ColorProfile(setting string, env platform.MapEnv, out io.Writer) colorprofile.Profile {
	switch setting {
	case "never":
		return colorprofile.ASCII
	case "always":
		return colorprofile.ANSI256
	}
	if noColor(env) {
		return colorprofile.ASCII
	}
	environ := make([]string, 0, len(env))
	for key, value := range env {
		environ = append(environ, key+"="+value)
	}
	return colorprofile.Detect(out, environ)
}

// ColorWriter downsamples the styles written to out according to the ui.color
// setting, NO_COLOR and the terminal.
func ColorWriter(setting string, env platform.MapEnv, out io.Writer) io.Writer {
	return &colorprofile.Writer{Forward: out, Profile: ColorProfile(setting, env, out)}
}

// noColor follows no-color.org: set and non-empty disables color.
func noColor(env platform.MapEnv) bool {
	value, ok := env.Lookup("NO_COLOR")
	return ok && value != ""
}
