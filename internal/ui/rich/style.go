// Package rich renders neoask UI elements with lipgloss/bubbletea.
package rich

import (
	"image/color"

	"charm.land/lipgloss/v2"

	"github.com/hwasub/neoask/internal/ui/rich/theme"
)

var (
	colorMuted  = theme.Muted
	colorAccent = theme.Accent
	colorAllow  = theme.Allow
	colorWarn   = theme.Warn
	colorBlock  = theme.Block
	colorError  = theme.Error
)

type styles struct {
	Header    lipgloss.Style
	HeaderTag lipgloss.Style
	Muted     lipgloss.Style
	Heading   lipgloss.Style
	Command   lipgloss.Style
	Operator  lipgloss.Style
	Token     lipgloss.Style
	Prompt    lipgloss.Style
	HotkeyTag lipgloss.Style
	Error     lipgloss.Style
}

var defaultStyles = styles{
	Header:    lipgloss.NewStyle().Foreground(colorAccent).Bold(true),
	HeaderTag: lipgloss.NewStyle().Foreground(colorMuted),
	Muted:     lipgloss.NewStyle().Foreground(colorMuted),
	Heading:   lipgloss.NewStyle().Bold(true),
	Command:   lipgloss.NewStyle(),
	Operator:  lipgloss.NewStyle().Foreground(colorAccent),
	Token:     lipgloss.NewStyle().Foreground(colorAccent).Bold(true),
	Prompt:    lipgloss.NewStyle().Foreground(colorAccent).Bold(true),
	HotkeyTag: lipgloss.NewStyle().Foreground(colorAccent),
	Error:     lipgloss.NewStyle().Foreground(colorError),
}

func verdictColor(verdict string) color.Color {
	return theme.VerdictColor(verdict)
}
