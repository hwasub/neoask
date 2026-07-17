package rich

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/hwasub/neoask/internal/ask"
	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/redact"
	"github.com/hwasub/neoask/internal/safety"
	"github.com/hwasub/neoask/internal/shell"
	"github.com/hwasub/neoask/internal/version"
)

type FollowUpNote = ask.FollowUpNote

const maxContentWidth = 108

func renderWidth(termWidth int) int {
	if termWidth <= 0 {
		return 96
	}
	width := termWidth - 4
	if width < 20 {
		width = termWidth
	}
	if width > maxContentWidth {
		width = maxContentWidth
	}
	return width
}

func RenderHeader() string {
	return defaultStyles.Header.Render("neoask") +
		defaultStyles.HeaderTag.Render(" v"+version.Version)
}

var commandAccentRE = regexp.MustCompile(`<[A-Z][A-Z0-9_]*>|&&|\|\||>>|[|;<>]`)

func RenderCommand(command string) string {
	var output strings.Builder
	last := 0
	for _, match := range commandAccentRE.FindAllStringIndex(command, -1) {
		if match[0] > last {
			output.WriteString(defaultStyles.Command.Render(command[last:match[0]]))
		}
		token := command[match[0]:match[1]]
		if strings.HasPrefix(token, "<") && strings.HasSuffix(token, ">") {
			output.WriteString(defaultStyles.Token.Render(token))
		} else {
			output.WriteString(defaultStyles.Operator.Render(token))
		}
		last = match[1]
	}
	if last < len(command) {
		output.WriteString(defaultStyles.Command.Render(command[last:]))
	}
	return output.String()
}

func RenderProposalPreview(
	width int,
	proposal *llm.CommandProposal,
	stdin *llm.StdinContext,
	notes []FollowUpNote,
) string {
	contentWidth := renderWidth(width)
	parts := []string{RenderHeader(), ""}
	if stdin != nil && stdin.Present {
		parts = append(parts, defaultStyles.Muted.Render(
			i18n.T("ui.rich.label.stdin_received", formatBytes(stdin.Bytes)),
		), "")
	}

	commandLine := lipgloss.JoinHorizontal(lipgloss.Top,
		defaultStyles.Prompt.Render("❯ "),
		lipgloss.NewStyle().Width(contentWidth-2).Render(RenderCommand(proposal.Command)),
	)
	parts = append(parts,
		commandLine,
		lipgloss.NewStyle().Foreground(colorMuted).Width(contentWidth-2).MarginLeft(2).Render(proposal.Explanation),
	)

	placeholders := unresolvedPlaceholders(proposal)
	if len(placeholders) > 0 {
		parts = append(parts, "", defaultStyles.Heading.Render(i18n.T("ui.rich.heading.values_required")))
		for _, placeholder := range placeholders {
			description := i18n.T("ui.plain.proposal.value_required_default")
			if placeholder.Description != nil && *placeholder.Description != "" {
				description = *placeholder.Description
			}
			parts = append(parts, "  "+defaultStyles.Token.Render("<"+placeholder.Name+">")+" "+defaultStyles.Muted.Render(description))
		}
	}

	if len(notes) > 0 {
		parts = append(parts, "", defaultStyles.Heading.Render(i18n.T("ui.rich.heading.follow_up_answers")))
		for _, note := range notes {
			parts = append(parts,
				"  "+defaultStyles.HotkeyTag.Render("Q ")+note.Question,
				"  "+defaultStyles.HotkeyTag.Render("A ")+note.Answer,
			)
		}
	}

	if len(proposal.Alternatives) > 0 {
		parts = append(parts, "", defaultStyles.Heading.Render(i18n.T("ui.rich.heading.alternatives")))
		for index, alternative := range proposal.Alternatives {
			parts = append(parts, lipgloss.NewStyle().Width(contentWidth-2).MarginLeft(2).
				Render(strconv.Itoa(index+1)+". "+RenderCommand(alternative.Command)))
			if alternative.Label != "" {
				parts = append(parts, "     "+defaultStyles.Muted.Render(alternative.Label))
			}
		}
	}

	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}

func RenderDecisionSummary(width int, result *classifier.Result, placeholdersPending bool) string {
	contentWidth := renderWidth(width)
	if result == nil {
		if !placeholdersPending {
			return ""
		}
		line := lipgloss.NewStyle().Foreground(colorAccent).Bold(true).
			Render("○ " + i18n.T("ui.rich.verdict.pending"))
		return lipgloss.JoinVertical(lipgloss.Left,
			line,
			"  "+defaultStyles.Muted.Render(i18n.T("ui.rich.label.fill_required_first")),
		)
	}

	symbol, headline := verdictPresentation(result.Verdict)
	verdictStyle := lipgloss.NewStyle().Foreground(verdictColor(string(result.Verdict))).Bold(true)
	parts := []string{
		verdictStyle.Render(symbol+" "+headline) + "  " + verdictStyle.Render(strings.ToUpper(string(result.Verdict))),
		lipgloss.NewStyle().Width(contentWidth - 2).MarginLeft(2).
			Render(classificationSummary(result) + "  " + defaultStyles.HotkeyTag.Render(i18n.T("ui.rich.detail.hint"))),
	}
	if reason := primaryReason(result); reason != "" {
		parts = append(parts, lipgloss.NewStyle().Width(contentWidth-2).MarginLeft(2).Render(reason))
	}
	if nativeTakesPrecedence(result) {
		parts = append(parts, lipgloss.NewStyle().Foreground(colorMuted).Width(contentWidth-2).MarginLeft(2).
			Render(i18n.T("ui.rich.policy.native_precedence")))
	}
	if result.Verdict == classifier.VerdictBlock {
		parts = append(parts, "  "+lipgloss.NewStyle().Foreground(colorBlock).Render(i18n.T("ui.rich.label.block_notice")))
	}
	if result.Verdict == classifier.VerdictError {
		parts = append(parts, "  "+lipgloss.NewStyle().Foreground(colorError).Render(i18n.T("ui.rich.label.classification_error")))
	}
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}

func RenderClassificationDetails(width int, result *classifier.Result) string {
	if result == nil {
		return ""
	}
	contentWidth := renderWidth(width)
	parts := []string{
		defaultStyles.Heading.Render(i18n.T("ui.rich.detail.heading")),
		defaultStyles.Muted.Render(strings.Repeat("─", min(contentWidth, 56))),
		"",
		detailStatusLine(i18n.T("ui.rich.detail.native"), string(result.Native.Verdict)),
	}
	if result.Native.Source != "" {
		parts = append(parts, detailField(i18n.T("ui.rich.label.source"), result.Native.Source, contentWidth, colorMuted))
	}
	for _, finding := range result.Native.Findings {
		ruleStyle := lipgloss.NewStyle().Foreground(severityColor(string(finding.Severity))).Bold(true)
		parts = append(parts,
			detailField(i18n.T("ui.rich.detail.rule"), ruleStyle.Render(finding.RuleID), contentWidth, colorWhite),
			detailField(i18n.T("ui.rich.detail.reason"), detailText(finding.Message), contentWidth, colorWhite),
		)
		if finding.Remediation != "" {
			parts = append(parts, detailField(i18n.T("ui.rich.detail.remediation"), detailText(finding.Remediation), contentWidth, colorWhite))
		}
	}
	if result.NativeError != "" {
		parts = append(parts, "  "+defaultStyles.Error.Render(detailText(result.NativeError)))
	}

	parts = append(parts, "")
	if result.LLM == nil {
		parts = append(parts, detailStatusLine(i18n.T("ui.rich.detail.llm"), i18n.T("ui.rich.label.unavailable")))
	} else {
		parts = append(parts,
			detailStatusLine(i18n.T("ui.rich.detail.llm"), string(result.LLM.Outcome)),
			detailField(i18n.T("ui.rich.label.risk"), strings.ToUpper(string(result.LLM.RiskLevel)), contentWidth, colorWhite),
			detailField(i18n.T("ui.rich.label.authorization"), strings.ToUpper(string(result.LLM.Authorization)), contentWidth, colorWhite),
			detailField(i18n.T("ui.rich.detail.reason"), detailText(result.LLM.Rationale), contentWidth, colorWhite),
		)
	}
	if result.LLMError != "" {
		parts = append(parts, "  "+defaultStyles.Error.Render(detailText(result.LLMError)))
	}
	for _, finding := range result.PolicyFindings {
		parts = append(parts, "  "+i18n.T("ui.rich.label.policy")+"  "+defaultStyles.Muted.Render(finding.Code))
	}

	parts = append(parts, "", detailStatusLine(i18n.T("ui.rich.detail.final_policy"), string(result.Verdict)))
	if nativeTakesPrecedence(result) {
		parts = append(parts, "  "+defaultStyles.Muted.Render(i18n.T("ui.rich.policy.native_precedence")))
	}
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}

func RenderProposal(
	width int,
	_ string,
	proposal *llm.CommandProposal,
	result *classifier.Result,
	stdin *llm.StdinContext,
	notes []FollowUpNote,
) string {
	parts := []string{RenderProposalPreview(width, proposal, stdin, notes)}
	if summary := RenderDecisionSummary(width, result, hasUnresolvedPlaceholders(proposal)); summary != "" {
		parts = append(parts, "", summary)
	}
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}

func RenderAnswer(width int, answer *llm.AnswerResponse) string {
	contentWidth := renderWidth(width)
	parts := []string{RenderHeader(), "", defaultStyles.Heading.Render(i18n.T("ui.rich.heading.answer")), lipgloss.NewStyle().Width(contentWidth).Render(answer.Answer)}
	if answer.InputSummary != nil && *answer.InputSummary != "" {
		parts = append(parts, "", defaultStyles.Muted.Render(*answer.InputSummary))
	}
	if len(answer.Citations) > 0 {
		parts = append(parts, "", defaultStyles.Heading.Render(i18n.T("ui.rich.heading.citations")))
		for _, citation := range answer.Citations {
			parts = append(parts, "  "+citation)
		}
	}
	if len(answer.Warnings) > 0 {
		parts = append(parts, "", defaultStyles.Heading.Render(i18n.T("ui.rich.heading.warnings")))
		for _, warning := range answer.Warnings {
			parts = append(parts, lipgloss.NewStyle().Foreground(colorWarn).Render("  "+warning))
		}
	}
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}

func classificationSummary(result *classifier.Result) string {
	parts := []string{summaryMetric(
		i18n.T("ui.rich.label.native"),
		strings.ToUpper(string(result.Native.Verdict)),
		verdictColor(string(result.Native.Verdict)),
	)}
	if result.LLM == nil {
		parts = append(parts, summaryMetric(i18n.T("ui.rich.label.llm"), i18n.T("ui.rich.label.unavailable"), colorMuted))
	} else {
		parts = append(parts,
			summaryMetric(i18n.T("ui.rich.label.llm"), strings.ToUpper(string(result.LLM.Outcome)), verdictColor(string(result.LLM.Outcome))),
			summaryMetric(i18n.T("ui.rich.label.llm_risk"), strings.ToUpper(string(result.LLM.RiskLevel)), riskColor(string(result.LLM.RiskLevel))),
			summaryMetric(i18n.T("ui.rich.label.auth_short"), strings.ToUpper(string(result.LLM.Authorization)), colorWhite),
		)
	}
	return strings.Join(parts, defaultStyles.Muted.Render(" · "))
}

func summaryMetric(label, value string, color lipgloss.Color) string {
	return defaultStyles.Muted.Render(label+" ") + lipgloss.NewStyle().Foreground(color).Bold(true).Render(value)
}

func primaryReason(result *classifier.Result) string {
	if len(result.Native.Findings) > 0 {
		return compactText(result.Native.Findings[0].Message, 220)
	}
	if result.NativeError != "" {
		return compactText(result.NativeError, 220)
	}
	if result.LLM != nil && result.LLM.Rationale != "" {
		return compactText(result.LLM.Rationale, 220)
	}
	if result.LLMError != "" {
		return compactText(result.LLMError, 220)
	}
	if len(result.PolicyFindings) > 0 {
		return i18n.T("ui.rich.label.policy") + " " + result.PolicyFindings[0].Code
	}
	return ""
}

func nativeTakesPrecedence(result *classifier.Result) bool {
	if result == nil || result.LLM == nil || result.LLM.Outcome != classifier.OutcomeAllow {
		return false
	}
	return result.Native.Verdict == safety.VerdictWarn || result.Native.Verdict == safety.VerdictBlock || result.Native.Verdict == safety.VerdictError
}

func verdictPresentation(verdict classifier.Verdict) (string, string) {
	switch verdict {
	case classifier.VerdictAllow:
		return "●", i18n.T("ui.rich.verdict.allow")
	case classifier.VerdictWarn:
		return "▲", i18n.T("ui.rich.verdict.warn")
	case classifier.VerdictBlock:
		return "■", i18n.T("ui.rich.verdict.block")
	default:
		return "◆", i18n.T("ui.rich.verdict.error")
	}
}

func detailStatusLine(label, verdict string) string {
	upper := strings.ToUpper(verdict)
	return defaultStyles.Heading.Render(label) + "  " +
		lipgloss.NewStyle().Foreground(verdictColor(strings.ToLower(verdict))).Bold(true).Render(upper)
}

func detailField(label, value string, width int, valueColor lipgloss.Color) string {
	labelWidth := 17
	if width < 48 {
		labelWidth = 14
	}
	labelPart := lipgloss.NewStyle().Foreground(colorMuted).Width(labelWidth).Render("  " + label)
	valuePart := lipgloss.NewStyle().Foreground(valueColor).Width(max(1, width-labelWidth)).Render(value)
	return lipgloss.JoinHorizontal(lipgloss.Top, labelPart, valuePart)
}

func unresolvedPlaceholders(proposal *llm.CommandProposal) []llm.CommandPlaceholder {
	known := make(map[string]llm.CommandPlaceholder, len(proposal.Placeholders))
	for _, placeholder := range proposal.Placeholders {
		known[placeholder.Name] = placeholder
	}
	names := shell.PlaceholderNamesInCommand(proposal.Command)
	result := make([]llm.CommandPlaceholder, 0, len(names))
	for _, name := range names {
		if placeholder, ok := known[name]; ok {
			result = append(result, placeholder)
		} else {
			result = append(result, llm.CommandPlaceholder{Name: name, Prompt: i18n.T("shell.placeholder_prompt", name)})
		}
	}
	return result
}

func hasUnresolvedPlaceholders(proposal *llm.CommandProposal) bool {
	return len(shell.PlaceholderNamesInCommand(proposal.Command)) > 0
}

func compactText(value string, maxBytes int) string {
	value = redact.Text(value)
	if len(value) <= maxBytes {
		return value
	}
	return strings.TrimSpace(redact.TruncateUTF8(value, maxBytes-len("…"))) + "…"
}

func detailText(value string) string {
	return compactText(value, 2000)
}

func formatBytes(bytes int) string {
	if bytes < 1024 {
		return strconv.Itoa(bytes) + " B"
	}
	if bytes < 1024*1024 {
		return strconv.FormatFloat(float64(bytes)/1024, 'f', 1, 64) + " KB"
	}
	return strconv.FormatFloat(float64(bytes)/(1024*1024), 'f', 1, 64) + " MB"
}
