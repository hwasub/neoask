package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenderHistoryTableAlignsMixedWidths(t *testing.T) {
	rows := []HistoryRow{
		{When: "just now", ID: "abcd1234", Decision: "ran", Mode: "command", Prompt: "short"},
		{When: "3 minutes ago", ID: "ef567890", Decision: "cancelled", Mode: "answer", Prompt: "longer prompt text"},
		{When: "yesterday", ID: "0011aabb", Decision: "blocked", Mode: "command", Prompt: "p"},
	}
	out := RenderHistoryTable(rows, false)
	lines := strings.Split(out, "\n")
	require.Len(t, lines, 4)

	idCols := make([]int, 0, len(lines))
	for _, line := range lines {
		for _, id := range []string{"ID", "abcd1234", "ef567890", "0011aabb"} {
			if col := strings.Index(line, id); col >= 0 {
				idCols = append(idCols, col)
			}
		}
	}
	require.Len(t, idCols, 4)
	for _, col := range idCols[1:] {
		assert.Equal(t, idCols[0], col, "ID column must align across header and rows")
	}
	assert.NotContains(t, out, "\x1b[")
}

func TestRenderHistoryTableStyledColorsDecisionOnly(t *testing.T) {
	// Test output is not a TTY, so force a color profile the way
	// ui.color=always does in production.
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(prev)

	rows := []HistoryRow{
		{When: "just now", ID: "abcd1234", Decision: "ran", Mode: "command", Prompt: "x", Tone: "ok"},
		{When: "just now", ID: "abcd5678", Decision: "blocked", Mode: "command", Prompt: "y", Tone: "danger"},
	}
	out := RenderHistoryTable(rows, true)
	assert.Contains(t, out, "\x1b[")

	// Stripping the styling must reproduce the unstyled layout exactly.
	stripped := stripANSI(out)
	assert.Equal(t, RenderHistoryTable(rows, false), stripped)
}

func TestRenderHistoryTableAlignsCJKCells(t *testing.T) {
	rows := []HistoryRow{
		{When: "방금 전", ID: "abcd1234", Decision: "실행됨", Mode: "명령", Prompt: "큰 파일 찾기"},
		{When: "어제", ID: "ef567890", Decision: "취소됨", Mode: "답변", Prompt: "권한 설명"},
	}
	lines := strings.Split(RenderHistoryTable(rows, false), "\n")
	require.Len(t, lines, 3)

	for index, id := range []string{"ID", "abcd1234", "ef567890"} {
		byteIndex := strings.Index(lines[index], id)
		require.GreaterOrEqual(t, byteIndex, 0)
		assert.Equal(t, 9, lipgloss.Width(lines[index][:byteIndex]))
	}
}

func stripANSI(s string) string {
	var b strings.Builder
	inEscape := false
	for _, r := range s {
		switch {
		case inEscape:
			if r == 'm' {
				inEscape = false
			}
		case r == '\x1b':
			inEscape = true
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
