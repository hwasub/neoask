// Package theme is the single source of the rich-UI color palette. Both the
// rich renderer and its bubbletea screens consume these values; no other file
// may define palette color literals.
//
// Every value has a mid luminance so it stays readable on both light and dark
// terminals (theme_test.go checks the contrast). Primary text sets no color
// and therefore follows the terminal's own foreground.
package theme

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

var (
	Muted  = lipgloss.Color("243")
	Accent = lipgloss.Color("31")
	Allow  = lipgloss.Color("28")
	Warn   = lipgloss.Color("130")
	Block  = lipgloss.Color("196")
	Error  = lipgloss.Color("133")
)

// VerdictColor maps a verdict string to its palette color. "error" (review
// unavailable) is deliberately distinct from "block" (dangerous); the ◆ / ■
// glyph difference remains the primary channel.
func VerdictColor(verdict string) color.Color {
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
