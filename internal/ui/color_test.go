package ui

import (
	"bytes"
	"io"
	"testing"

	"github.com/charmbracelet/colorprofile"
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

func TestColorProfile(t *testing.T) {
	var out bytes.Buffer
	noColor := platform.MapEnv{"NO_COLOR": "1", "TERM": "xterm-256color"}
	forced := platform.MapEnv{"CLICOLOR_FORCE": "1", "TERM": "xterm-256color"}
	assert.Equal(t, colorprofile.ASCII, ColorProfile("never", forced, &out))
	assert.Equal(t, colorprofile.ANSI256, ColorProfile("always", noColor, &out))
	assert.Equal(t, colorprofile.ASCII, ColorProfile("auto", noColor, &out))
	assert.Equal(t, colorprofile.ANSI256, ColorProfile("auto", forced, &out))
}

func TestColorWriterRemovesColorsButKeepsText(t *testing.T) {
	var out bytes.Buffer
	_, err := io.WriteString(ColorWriter("never", platform.MapEnv{}, &out), "\x1b[38;5;31mhello\x1b[m 안녕")
	assert.NoError(t, err)
	assert.NotContains(t, out.String(), "38;5")
	assert.Equal(t, "hello 안녕", stripANSI(out.String()))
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
