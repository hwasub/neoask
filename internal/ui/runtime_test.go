package ui

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/config"
)

// makeOpts builds a SelectOptions with sane defaults for the selector tests.
func makeOpts(mod func(*SelectOptions)) SelectOptions {
	o := SelectOptions{
		UI:          config.UIConfig{Mode: "auto"},
		Stdin:       new(bytes.Buffer),
		Stdout:      new(bytes.Buffer),
		Stderr:      new(bytes.Buffer),
		StdinIsTTY:  true,
		StdoutIsTTY: true,
		StderrIsTTY: true,
		Env:         map[string]string{},
		Width:       100,
	}
	if mod != nil {
		mod(&o)
	}
	return o
}

// TUI9: --plain overrides ui.mode=rich.
func TestSelectModePlainFlagBeatsRich(t *testing.T) {
	t.Parallel()
	opts := makeOpts(func(o *SelectOptions) {
		o.UI.Mode = "rich"
		o.Plain = true
	})
	_, _, _, _, mode := SelectPromptIO(opts)
	require.Equal(t, ModePlain, mode)
}

// TUI10: TERM=dumb forces plain even when --rich is set.
func TestSelectModeTermDumbBeatsRichFlag(t *testing.T) {
	t.Parallel()
	opts := makeOpts(func(o *SelectOptions) {
		o.Rich = true
		o.Env["TERM"] = "dumb"
	})
	_, _, _, _, mode := SelectPromptIO(opts)
	require.Equal(t, ModePlain, mode)
}

// TUI11: CI env (CI=true) selects plain.
func TestSelectModeCIEnvSelectsPlain(t *testing.T) {
	t.Parallel()
	opts := makeOpts(func(o *SelectOptions) {
		o.UI.Mode = "rich"
		o.Env["CI"] = "true"
	})
	_, _, _, _, mode := SelectPromptIO(opts)
	require.Equal(t, ModePlain, mode)
}

// TUI11: GITHUB_ACTIONS env selects plain too.
func TestSelectModeGitHubActionsSelectsPlain(t *testing.T) {
	t.Parallel()
	opts := makeOpts(func(o *SelectOptions) {
		o.UI.Mode = "rich"
		o.Env["GITHUB_ACTIONS"] = "true"
	})
	_, _, _, _, mode := SelectPromptIO(opts)
	require.Equal(t, ModePlain, mode)
}

// TUI12: ui.mode=auto + TTY + no overrides => rich.
func TestSelectModeAutoTTYSelectsRich(t *testing.T) {
	t.Parallel()
	opts := makeOpts(nil)
	_, _, _, _, mode := SelectPromptIO(opts)
	require.Equal(t, ModeRich, mode)
}

// TUI13: ui.mode=auto + TTY missing => plain.
func TestSelectModeAutoNonTTYSelectsPlain(t *testing.T) {
	t.Parallel()
	opts := makeOpts(func(o *SelectOptions) {
		o.StdinIsTTY = false
	})
	_, _, _, _, mode := SelectPromptIO(opts)
	require.Equal(t, ModePlain, mode)
}

// TUI14: BuildRichPromptIO under non-TTY falls back to plain.
func TestBuildRichPromptIONonTTYFallsBackToPlain(t *testing.T) {
	t.Parallel()
	opts := makeOpts(func(o *SelectOptions) {
		o.UI.Mode = "rich"
		o.Rich = true
		o.StderrIsTTY = false
	})
	_, _, _, _, mode := SelectPromptIO(opts)
	require.Equal(t, ModePlain, mode)
}

// Verbose flag forces plain.
func TestSelectModeVerboseSelectsPlain(t *testing.T) {
	t.Parallel()
	opts := makeOpts(func(o *SelectOptions) {
		o.Verbose = true
		o.UI.Mode = "rich"
	})
	_, _, _, _, mode := SelectPromptIO(opts)
	require.Equal(t, ModePlain, mode)
}

// ui.mode=plain forces plain regardless of TTY.
func TestSelectModeUIPlainSelectsPlain(t *testing.T) {
	t.Parallel()
	opts := makeOpts(func(o *SelectOptions) {
		o.UI.Mode = "plain"
	})
	_, _, _, _, mode := SelectPromptIO(opts)
	require.Equal(t, ModePlain, mode)
}
