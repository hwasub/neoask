package ui

import (
	"testing"

	"github.com/muesli/termenv"
	"github.com/stretchr/testify/assert"

	"github.com/hwasub/neoask/internal/platform"
)

func TestColorEnabled(t *testing.T) {
	noColor := platform.MapEnv{"NO_COLOR": "1"}
	emptyNoColor := platform.MapEnv{"NO_COLOR": ""}
	plain := platform.MapEnv{}

	cases := []struct {
		name    string
		setting string
		env     platform.MapEnv
		isTTY   bool
		want    bool
	}{
		{"never wins over TTY", "never", plain, true, false},
		{"always wins over non-TTY", "always", plain, false, true},
		{"always wins over NO_COLOR", "always", noColor, true, true},
		{"auto follows TTY", "auto", plain, true, true},
		{"auto follows non-TTY", "auto", plain, false, false},
		{"empty setting behaves as auto", "", plain, true, true},
		{"NO_COLOR disables auto", "auto", noColor, true, false},
		{"empty NO_COLOR is ignored per spec", "auto", emptyNoColor, true, true},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, ColorEnabled(tc.setting, tc.env, tc.isTTY), tc.name)
	}
}

func TestColorProfileOverride(t *testing.T) {
	profile, ok := ColorProfileOverride("never", platform.MapEnv{})
	assert.True(t, ok)
	assert.Equal(t, termenv.Ascii, profile)

	profile, ok = ColorProfileOverride("always", platform.MapEnv{"NO_COLOR": "1"})
	assert.True(t, ok)
	assert.Equal(t, termenv.ANSI256, profile)

	profile, ok = ColorProfileOverride("auto", platform.MapEnv{"NO_COLOR": "1"})
	assert.True(t, ok)
	assert.Equal(t, termenv.Ascii, profile)

	_, ok = ColorProfileOverride("auto", platform.MapEnv{})
	assert.False(t, ok, "auto without NO_COLOR leaves library detection in charge")
}

// NO_COLOR means "no color", not "no TUI": it must not force plain mode.
func TestNoColorDoesNotForcePlainMode(t *testing.T) {
	opts := SelectOptions{
		StdinIsTTY:  true,
		StdoutIsTTY: true,
		StderrIsTTY: true,
		Env:         platform.MapEnv{"NO_COLOR": "1"},
	}
	assert.True(t, useRichUI(opts))
}
