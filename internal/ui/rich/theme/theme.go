// Package theme is the single source of the rich-UI color palette. Both the
// rich renderer and its bubbletea screens consume these values; no other file
// may define palette color literals.
package theme

import "github.com/charmbracelet/lipgloss"

var (
	Muted  = lipgloss.Color("245")
	Normal = lipgloss.Color("252")
	Accent = lipgloss.Color("51")
	Allow  = lipgloss.Color("46")
	Warn   = lipgloss.Color("226")
	Block  = lipgloss.Color("196")
	Error  = lipgloss.Color("208")
	White  = lipgloss.Color("231")
)

// VerdictColor maps a verdict string to its palette color. "error" (review
// unavailable) is deliberately distinct from "block" (dangerous); the ◆ / ■
// glyph difference remains the primary channel.
func VerdictColor(verdict string) lipgloss.Color {
	switch verdict {
	case "allow":
		return Allow
	case "warn":
		return Warn
	case "block", "deny":
		return Block
	case "error":
		return Error
	default:
		return Muted
	}
}
