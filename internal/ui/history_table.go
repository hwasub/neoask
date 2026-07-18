package ui

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"

	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/ui/rich/theme"
)

// HistoryRow is one rendered history entry. Tone selects the decision-cell
// color in styled mode: "ok", "danger", "muted", or "" for default.
type HistoryRow struct {
	When     string
	ID       string
	Decision string
	Mode     string
	Prompt   string
	Tone     string
}

var (
	historyHeaderStyle = lipgloss.NewStyle().Bold(true)
	historyOKStyle     = lipgloss.NewStyle().Foreground(theme.Allow)
	historyDangerStyle = lipgloss.NewStyle().Foreground(theme.Block)
	historyMutedStyle  = lipgloss.NewStyle().Foreground(theme.Muted)
)

// RenderHistoryTable renders the history listing with columns sized to their
// content. Padding is measured on unstyled text so colors never break
// alignment; unstyled output contains no ANSI sequences.
func RenderHistoryTable(rows []HistoryRow, styled bool) string {
	header := HistoryRow{
		When:     i18n.T("history.list.header.when"),
		ID:       i18n.T("history.list.header.id"),
		Decision: i18n.T("history.list.header.decision"),
		Mode:     i18n.T("history.list.header.mode"),
		Prompt:   i18n.T("history.list.header.prompt"),
	}
	all := append([]HistoryRow{header}, rows...)
	var whenW, idW, decisionW, modeW int
	for _, row := range all {
		whenW = maxInt(whenW, utf8.RuneCountInString(row.When))
		idW = maxInt(idW, utf8.RuneCountInString(row.ID))
		decisionW = maxInt(decisionW, utf8.RuneCountInString(row.Decision))
		modeW = maxInt(modeW, utf8.RuneCountInString(row.Mode))
	}

	lines := make([]string, 0, len(all))
	for i, row := range all {
		cells := []string{
			padRight(row.When, whenW),
			padRight(row.ID, idW),
			padRight(row.Decision, decisionW),
			padRight(row.Mode, modeW),
			row.Prompt,
		}
		if styled {
			if i == 0 {
				for j := range cells {
					cells[j] = historyHeaderStyle.Render(cells[j])
				}
			} else if style, ok := toneStyle(row.Tone); ok {
				cells[2] = style.Render(cells[2])
			}
		}
		lines = append(lines, strings.TrimRight(strings.Join(cells, "  "), " "))
	}
	return strings.Join(lines, "\n")
}

func toneStyle(tone string) (lipgloss.Style, bool) {
	switch tone {
	case "ok":
		return historyOKStyle, true
	case "danger":
		return historyDangerStyle, true
	case "muted":
		return historyMutedStyle, true
	default:
		return lipgloss.Style{}, false
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
