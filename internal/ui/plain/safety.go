package plain

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/redact"
	"github.com/hwasub/neoask/internal/safety"
)

func RenderClassification(result classifier.Result) string {
	lines := []string{
		i18n.T("ui.plain.section.safety"),
		Indent(classifierVerdictBadge(result.Verdict)+" "+verdictHeadline(result.Verdict), 2),
		Indent(classificationSummary(result.Verdict), 4),
		Indent(i18n.T("ui.plain.classification.native", verdictBadge(result.Native.Verdict), result.Native.Source), 2),
		Indent(SummarizeSafety(result.Native), 4),
	}
	for _, finding := range result.Native.Findings {
		lines = append(lines, Indent(renderFinding(finding), 4))
	}
	if result.NativeError != "" {
		lines = append(lines, Indent(i18n.T("ui.plain.classification.error", renderClassificationText(result.NativeError)), 4))
	}
	if result.LLM != nil {
		lines = append(lines,
			Indent(i18n.T("ui.plain.classification.llm", strings.ToUpper(string(result.LLM.RiskLevel)), strings.ToUpper(string(result.LLM.Authorization)), strings.ToUpper(string(result.LLM.Outcome))), 2),
			Indent(renderClassificationText(result.LLM.Rationale), 4),
		)
	} else {
		lines = append(lines, Indent(i18n.T("ui.plain.classification.llm_unavailable"), 2))
	}
	if result.LLMError != "" {
		lines = append(lines, Indent(i18n.T("ui.plain.classification.error", renderClassificationText(result.LLMError)), 4))
	}
	for _, finding := range result.PolicyFindings {
		lines = append(lines, Indent(i18n.T("ui.plain.classification.policy_finding", finding.Code), 2))
	}
	switch result.Verdict {
	case classifier.VerdictWarn:
		lines = append(lines, "", Indent(i18n.T("ui.shared.verdict.frame.warn"), 2))
	case classifier.VerdictBlock:
		lines = append(lines, "", Indent(i18n.T("ui.shared.verdict.frame.block"), 2))
		lines = append(lines, Indent(i18n.T("ui.plain.safety.block_notice"), 2))
	case classifier.VerdictError:
		lines = append(lines, "", Indent(i18n.T("ui.plain.classification.error_notice"), 2))
	}
	return strings.Join(lines, "\n")
}

func classificationSummary(verdict classifier.Verdict) string {
	return i18n.T("ui.plain.classification.summary." + string(verdict))
}

func verdictHeadline(verdict classifier.Verdict) string {
	return i18n.T("ui.shared.verdict.headline." + string(verdict))
}

func classifierVerdictBadge(verdict classifier.Verdict) string {
	return i18n.T("ui.plain.safety.verdict." + string(verdict))
}

func renderClassificationText(value string) string {
	return ansi.Truncate(redact.Text(value), 1000, "…")
}

// RenderSafety renders a safety result without ANSI styling. Verdict badges
// are bracketed plain-text labels.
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
	return strings.Join(lines, "\n")
}

func SummarizeSafety(result safety.SafetyCheckResult) string {
	if result.Verdict == safety.VerdictAllow {
		return i18n.T("ui.plain.safety.summary.allow")
	}
	if result.Verdict == safety.VerdictError {
		return i18n.T("ui.plain.safety.summary.error")
	}
	count := len(result.Findings)
	key := "ui.plain.safety.summary.findings_many"
	if count == 1 {
		key = "ui.plain.safety.summary.findings_one"
	}
	return i18n.T(key, count)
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
