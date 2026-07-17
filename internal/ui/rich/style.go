// Package rich renders neoask UI elements with lipgloss/bubbletea.
//
// All user-facing strings flow through internal/i18n; technical constants
// (ANSI sequences, color codes) are not user-facing and stay literal.
package rich

import "github.com/charmbracelet/lipgloss"

var (
	colorMuted   = lipgloss.Color("245") // gray
	colorAccent  = lipgloss.Color("51")  // cyan
	colorPrimary = lipgloss.Color("46")  // green
	colorWarn    = lipgloss.Color("226") // yellow
	colorBlock   = lipgloss.Color("196") // red
	colorError   = lipgloss.Color("201") // magenta
	colorWhite   = lipgloss.Color("231")
)

// styles bundles the named lipgloss styles used across screens.
type styles struct {
	Header       lipgloss.Style
	HeaderTag    lipgloss.Style
	Muted        lipgloss.Style
	Heading      lipgloss.Style
	Command      lipgloss.Style
	CommandBlock lipgloss.Style
	Token        lipgloss.Style
	Frame        lipgloss.Style
	Panel        lipgloss.Style
	SafetyPane   lipgloss.Style
	HotkeyTag    lipgloss.Style
	Cursor       lipgloss.Style
	HelpLine     lipgloss.Style
	Error        lipgloss.Style
}

// defaultStyles constructs the canonical style palette. Held as a package
// var because it's stateless and never mutated.
var defaultStyles = styles{
	Header:    lipgloss.NewStyle().Foreground(colorAccent).Bold(true),
	HeaderTag: lipgloss.NewStyle().Foreground(colorMuted),
	Muted:     lipgloss.NewStyle().Foreground(colorMuted),
	Heading:   lipgloss.NewStyle().Foreground(colorWhite).Bold(true),
	Command:   lipgloss.NewStyle().Foreground(colorPrimary),
	CommandBlock: lipgloss.NewStyle().
		BorderStyle(lipgloss.ThickBorder()).
		BorderForeground(colorPrimary).
		BorderLeft(true).
		PaddingLeft(1),
	Token: lipgloss.NewStyle().Foreground(colorAccent).Bold(true),
	Frame: lipgloss.NewStyle().
		Border(lipgloss.NormalBorder()).
		BorderForeground(colorMuted).
		Padding(0, 1),
	Panel: lipgloss.NewStyle().
		Border(lipgloss.NormalBorder()).
		BorderForeground(colorMuted).
		Padding(0, 1),
	SafetyPane: lipgloss.NewStyle().
		Border(lipgloss.NormalBorder()).
		BorderForeground(colorMuted).
		Padding(0, 1),
	HotkeyTag: lipgloss.NewStyle().Foreground(colorAccent),
	Cursor:    lipgloss.NewStyle().Foreground(colorPrimary),
	HelpLine:  lipgloss.NewStyle().Foreground(colorMuted),
	Error:     lipgloss.NewStyle().Foreground(colorBlock),
}

// verdictColor maps a safety verdict string to the canonical lipgloss color.
//
// Keep verdict literals as map keys: they are wire-protocol sentinels, not
// user-facing strings.
func verdictColor(verdict string) lipgloss.Color {
	switch verdict {
	case "allow":
		return colorPrimary
	case "warn":
		return colorWarn
	case "block":
		return colorBlock
	case "error":
		return colorError
	default:
		return colorMuted
	}
}

// severityColor maps a finding severity to a lipgloss color.
func severityColor(sev string) lipgloss.Color {
	switch sev {
	case "high", "critical":
		return colorBlock
	case "medium":
		return colorWarn
	default:
		return colorMuted
	}
}
