// Package rich renders neoask UI elements with lipgloss/bubbletea.
package rich

import (
	"github.com/charmbracelet/lipgloss"

	"github.com/hwasub/neoask/internal/ui/rich/theme"
)

var (
	colorMuted  = theme.Muted
	colorNormal = theme.Normal
	colorAccent = theme.Accent
	colorAllow  = theme.Allow
	colorWarn   = theme.Warn
	colorBlock  = theme.Block
	colorError  = theme.Error
	colorWhite  = theme.White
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
	Cursor    lipgloss.Style
	HelpLine  lipgloss.Style
	Error     lipgloss.Style
}

var defaultStyles = styles{
	Header:    lipgloss.NewStyle().Foreground(colorAccent).Bold(true),
	HeaderTag: lipgloss.NewStyle().Foreground(colorMuted),
	Muted:     lipgloss.NewStyle().Foreground(colorMuted),
	Heading:   lipgloss.NewStyle().Foreground(colorWhite).Bold(true),
	Command:   lipgloss.NewStyle().Foreground(colorWhite),
	Operator:  lipgloss.NewStyle().Foreground(colorAccent),
	Token:     lipgloss.NewStyle().Foreground(colorAccent).Bold(true),
	Prompt:    lipgloss.NewStyle().Foreground(colorAccent).Bold(true),
	HotkeyTag: lipgloss.NewStyle().Foreground(colorAccent),
	Cursor:    lipgloss.NewStyle().Foreground(colorAccent).Bold(true),
	HelpLine:  lipgloss.NewStyle().Foreground(colorMuted),
	Error:     lipgloss.NewStyle().Foreground(colorError),
}

func verdictColor(verdict string) lipgloss.Color {
	return theme.VerdictColor(verdict)
}
