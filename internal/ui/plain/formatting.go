// Package plain renders neoask UI elements as plain text (no ANSI styling).
//
// All user-facing strings come from internal/i18n. Plain mode is the
// always-available baseline; the rich UI in S5 swaps in lipgloss styling.
package plain

import (
	"strconv"
	"strings"
)

// Indent prepends `spaces` blanks to every line of `text`.
func Indent(text string, spaces int) string {
	if text == "" {
		return strings.Repeat(" ", spaces)
	}
	prefix := strings.Repeat(" ", spaces)
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = prefix + line
	}
	return strings.Join(lines, "\n")
}

// FormatBytes mirrors src/ui/formatting.ts formatBytes.
func FormatBytes(bytes int) string {
	if bytes < 1024 {
		return strconv.Itoa(bytes) + " B"
	}
	if bytes < 1024*1024 {
		return floatString(float64(bytes)/1024.0, 1) + " KB"
	}
	return floatString(float64(bytes)/(1024.0*1024.0), 1) + " MB"
}

func floatString(v float64, decimals int) string {
	return strconv.FormatFloat(v, 'f', decimals, 64)
}
