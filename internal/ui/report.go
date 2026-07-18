package ui

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"

	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/ui/rich/theme"
)

type CheckStatus string

const (
	CheckOK   CheckStatus = "ok"
	CheckWarn CheckStatus = "warn"
	CheckFail CheckStatus = "fail"
	CheckSkip CheckStatus = "skip"
)

// Check is one diagnostic line in a report: a status, a short label, an
// optional detail, and an optional remediation hint shown under the check.
type Check struct {
	Status CheckStatus
	Label  string
	Detail string
	Hint   string
}

type Section struct {
	Title  string
	Checks []Check
}

var (
	reportTitleStyle = lipgloss.NewStyle().Bold(true)
	reportHintStyle  = lipgloss.NewStyle().Foreground(theme.Muted)
	reportOKStyle    = lipgloss.NewStyle().Foreground(theme.Allow)
	reportWarnStyle  = lipgloss.NewStyle().Foreground(theme.Warn)
	reportFailStyle  = lipgloss.NewStyle().Foreground(theme.Block)
	reportSkipStyle  = lipgloss.NewStyle().Foreground(theme.Muted)
)

// RenderReport renders grouped checks. Styled output uses the shared verdict
// glyphs (● ▲ ■ ○) with color; unstyled output uses bracketed ASCII badges
// and no ANSI sequences.
func RenderReport(sections []Section, styled bool) string {
	var lines []string
	for i, section := range sections {
		if i > 0 {
			lines = append(lines, "")
		}
		title := section.Title
		if styled {
			title = reportTitleStyle.Render(title)
		}
		lines = append(lines, title)
		labelWidth := 0
		for _, check := range section.Checks {
			if n := utf8.RuneCountInString(check.Label); n > labelWidth {
				labelWidth = n
			}
		}
		for _, check := range section.Checks {
			line := "  " + statusMarker(check.Status, styled) + " " + padRight(check.Label, labelWidth)
			if check.Detail != "" {
				line += "  " + check.Detail
			}
			lines = append(lines, strings.TrimRight(line, " "))
			if check.Hint != "" {
				hint := check.Hint
				if styled {
					hint = reportHintStyle.Render(hint)
				}
				lines = append(lines, "      "+hint)
			}
		}
	}
	lines = append(lines, "", RenderReportSummary(sections))
	return strings.Join(lines, "\n")
}

// RenderReportSummary counts statuses across all sections.
func RenderReportSummary(sections []Section) string {
	var ok, warn, fail, skip int
	for _, section := range sections {
		for _, check := range section.Checks {
			switch check.Status {
			case CheckWarn:
				warn++
			case CheckFail:
				fail++
			case CheckSkip:
				skip++
			default:
				ok++
			}
		}
	}
	summary := i18n.T("ui.report.summary", ok, warn, fail)
	if skip > 0 {
		summary += i18n.T("ui.report.summary_skipped", skip)
	}
	return summary
}

// ReportHasFailure reports whether any check failed.
func ReportHasFailure(sections []Section) bool {
	for _, section := range sections {
		for _, check := range section.Checks {
			if check.Status == CheckFail {
				return true
			}
		}
	}
	return false
}

func statusMarker(status CheckStatus, styled bool) string {
	if !styled {
		switch status {
		case CheckWarn:
			return padRight(i18n.T("ui.report.badge.warn"), 6)
		case CheckFail:
			return padRight(i18n.T("ui.report.badge.fail"), 6)
		case CheckSkip:
			return padRight(i18n.T("ui.report.badge.skip"), 6)
		default:
			return padRight(i18n.T("ui.report.badge.ok"), 6)
		}
	}
	switch status {
	case CheckWarn:
		return reportWarnStyle.Render("▲")
	case CheckFail:
		return reportFailStyle.Render("■")
	case CheckSkip:
		return reportSkipStyle.Render("○")
	default:
		return reportOKStyle.Render("●")
	}
}

func padRight(value string, width int) string {
	if pad := width - utf8.RuneCountInString(value); pad > 0 {
		return value + strings.Repeat(" ", pad)
	}
	return value
}
