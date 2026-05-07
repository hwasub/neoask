package plain

import (
	"strings"

	"github.com/sheeki03/neoask/internal/i18n"
	"github.com/sheeki03/neoask/internal/safety"
)

// RenderSafety mirrors src/ui/safety.ts renderSafety.
//
// Plain mode produces no ANSI; verdict badges are bracketed plain-text labels.
func RenderSafety(result safety.SafetyCheckResult) string {
	lines := []string{
		i18n.T("ui.plain.section.safety"),
		Indent(verdictBadge(result.Verdict)+" "+SummarizeSafety(result), 2),
	}
	for _, finding := range result.Findings {
		lines = append(lines, Indent(renderFinding(finding), 2))
	}
	if result.Verdict == safety.VerdictBlock {
		lines = append(lines, "", Indent(i18n.T("ui.plain.safety.block_notice"), 2))
	}
	if result.Verdict == safety.VerdictError {
		lines = append(lines, "", Indent(i18n.T("ui.plain.safety.error_notice"), 2))
	}
	if result.FallbackUsed {
		var msg string
		if result.PrimaryError != nil {
			msg = i18n.T("ui.plain.safety.fallback_used_unavailable")
		} else {
			msg = i18n.T("ui.plain.safety.fallback_used_extra")
		}
		lines = append(lines, Indent(msg, 2))
		if result.Suggestion != "" {
			lines = append(lines, Indent(result.Suggestion, 2))
		}
	}
	return strings.Join(lines, "\n")
}

// SummarizeSafety mirrors src/ui/safety.ts summarizeSafety.
func SummarizeSafety(result safety.SafetyCheckResult) string {
	if result.Verdict == safety.VerdictAllow {
		return i18n.T("ui.plain.safety.summary.allow")
	}
	if result.Verdict == safety.VerdictError {
		return i18n.T("ui.plain.safety.summary.error")
	}
	suffix := ""
	if result.FallbackUsed {
		suffix = i18n.T("ui.plain.safety.summary.fallback_suffix")
	}
	count := len(result.Findings)
	key := "ui.plain.safety.summary.findings_many"
	if count == 1 {
		key = "ui.plain.safety.summary.findings_one"
	}
	return i18n.T(key, count) + suffix
}

func renderFinding(f safety.SafetyFinding) string {
	severity := "[" + strings.ToUpper(string(f.Severity)) + "]"
	return severity + " " + f.RuleID + " - " + f.Title + "\n" + f.Message
}

func verdictBadge(v safety.SafetyVerdict) string {
	switch v {
	case safety.VerdictAllow:
		return i18n.T("ui.plain.safety.verdict.allow")
	case safety.VerdictWarn:
		return i18n.T("ui.plain.safety.verdict.warn")
	case safety.VerdictBlock:
		return i18n.T("ui.plain.safety.verdict.block")
	case safety.VerdictError:
		return i18n.T("ui.plain.safety.verdict.error")
	default:
		return "[" + strings.ToUpper(string(v)) + "]"
	}
}

