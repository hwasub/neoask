// Package rich renders neoask UI elements with lipgloss/bubbletea.
package rich

import "github.com/charmbracelet/lipgloss"

var (
	colorMuted  = lipgloss.Color("245")
	colorNormal = lipgloss.Color("252")
	colorAccent = lipgloss.Color("51")
	colorAllow  = lipgloss.Color("46")
	colorWarn   = lipgloss.Color("226")
	colorBlock  = lipgloss.Color("196")
	colorError  = lipgloss.Color("196")
	colorWhite  = lipgloss.Color("231")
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
	Error:     lipgloss.NewStyle().Foreground(colorBlock),
}

func verdictColor(verdict string) lipgloss.Color {
	switch verdict {
	case "allow":
		return colorAllow
	case "warn":
		return colorWarn
	case "block":
		return colorBlock
	case "deny":
		return colorBlock
	case "error":
		return colorError
	default:
		return colorMuted
	}
}
