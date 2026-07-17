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
	"github.com/hwasub/neoask/internal/shell"
	"github.com/hwasub/neoask/internal/version"
)

// hasUnresolvedPlaceholders returns true when the proposal's command still
// contains <UPPER_TOKEN> tokens.
func hasUnresolvedPlaceholders(proposal *llm.CommandProposal) bool {
	return len(shell.PlaceholderNamesInCommand(proposal.Command)) > 0
}

// unresolvedPlaceholders enumerates the still-unresolved placeholders in
// `proposal.Command`, joining model-supplied descriptors when present.
func unresolvedPlaceholders(proposal *llm.CommandProposal) []llm.CommandPlaceholder {
	known := make(map[string]llm.CommandPlaceholder, len(proposal.Placeholders))
	for _, p := range proposal.Placeholders {
		known[p.Name] = p
	}
	names := shell.PlaceholderNamesInCommand(proposal.Command)
	out := make([]llm.CommandPlaceholder, 0, len(names))
	for _, name := range names {
		if p, ok := known[name]; ok {
			out = append(out, p)
			continue
		}
		out = append(out, llm.CommandPlaceholder{
			Name:   name,
			Prompt: i18n.T("shell.placeholder_prompt", name),
		})
	}
	return out
}

// FollowUpNote is an alias of ask.FollowUpNote.
type FollowUpNote = ask.FollowUpNote

const (
	// WidthThreshold is the cutoff above which the proposal/classification
	// panes lay out side-by-side.
	WidthThreshold          = 110
	classificationPaneWidth = 40
)

// frameWidth clamps the usable frame width to [60, 140] and reserves 2 cols.
func frameWidth(termWidth int) int {
	w := termWidth - 2
	if w < 60 {
		w = 60
	}
	if w > 140 {
		w = 140
	}
	return w
}

// RenderHeader returns the "neoask v…" header line.
func RenderHeader() string {
	return defaultStyles.Header.Render("neoask") +
		defaultStyles.HeaderTag.Render(" v"+version.Version)
}

// RenderRequest renders the muted `ask "<request>"` line.
func RenderRequest(request string) string {
	return defaultStyles.Muted.Render(`ask "` + request + `"`)
}

var placeholderTokenRE = regexp.MustCompile(`<([A-Z][A-Z0-9_]*)>`)

// RenderCommand renders a command string with placeholder tokens highlighted.
// Tokens use accent color/bold; the rest uses the primary command color.
func RenderCommand(command string) string {
	var b strings.Builder
	last := 0
	for _, m := range placeholderTokenRE.FindAllStringIndex(command, -1) {
		if m[0] > last {
			b.WriteString(defaultStyles.Command.Render(command[last:m[0]]))
		}
		b.WriteString(defaultStyles.Token.Render(command[m[0]:m[1]]))
		last = m[1]
	}
	if last < len(command) {
		b.WriteString(defaultStyles.Command.Render(command[last:]))
	}
	return b.String()
}

// proposalLayout captures the geometry decisions for one render.
type proposalLayout struct {
	frameWidth int
	leftWidth  int
	horizontal bool
}

func contentWidth(total int, style lipgloss.Style) int {
	width := total - style.GetHorizontalFrameSize()
	if width < 1 {
		return 1
	}
	return width
}

// computeProposalLayout selects pane widths and orientation. The right pane
// stays wide enough for classification labels; the left fills the remainder.
func computeProposalLayout(termWidth int) proposalLayout {
	fw := frameWidth(termWidth)
	wide := termWidth >= WidthThreshold
	bodyWidth := contentWidth(fw, defaultStyles.Frame)
	leftTotalWidth := bodyWidth
	if wide {
		leftTotalWidth -= classificationPaneWidth + 2
	}
	leftWidth := contentWidth(leftTotalWidth, defaultStyles.Panel)
	return proposalLayout{frameWidth: fw, leftWidth: leftWidth, horizontal: wide}
}

// RenderProposal builds the proposal+safety screen. Width is the terminal
// width (fallback to 100 when unknown). All visible labels go through i18n.T.
func RenderProposal(
	width int,
	request string,
	proposal *llm.CommandProposal,
	result *classifier.Result,
	stdin *llm.StdinContext,
	notes []FollowUpNote,
) string {
	layout := computeProposalLayout(width)
	leftPane := buildProposalPane(proposal, notes, layout.leftWidth)
	rightPane := buildClassificationPane(result, hasUnresolvedPlaceholders(proposal))
	body := joinPanes(leftPane, rightPane, layout.horizontal)

	parts := []string{RenderHeader(), RenderRequest(request)}
	if stdin != nil && stdin.Present {
		parts = append(parts, defaultStyles.Muted.Render(
			i18n.T("ui.rich.label.stdin_received", formatBytes(stdin.Bytes)),
		))
	}
	parts = append(parts, "", body)

	return defaultStyles.Frame.Width(contentWidth(layout.frameWidth, defaultStyles.Frame)).
		Render(lipgloss.JoinVertical(lipgloss.Left, parts...))
}

func joinPanes(left, right string, horizontal bool) string {
	if right == "" {
		return left
	}
	if horizontal {
		return lipgloss.JoinHorizontal(lipgloss.Top, left, "  ", right)
	}
	return lipgloss.JoinVertical(lipgloss.Left, left, right)
}

func buildProposalPane(proposal *llm.CommandProposal, notes []FollowUpNote, width int) string {
	if width < 30 {
		width = 30
	}
	var lines []string
	lines = append(lines,
		defaultStyles.Heading.Render(i18n.T("ui.rich.heading.proposed_command")),
		"",
		defaultStyles.CommandBlock.Width(contentWidth(width, defaultStyles.CommandBlock)).Render(RenderCommand(proposal.Command)),
		"",
		defaultStyles.Heading.Render(i18n.T("ui.rich.heading.explanation")),
		proposal.Explanation,
	)

	placeholders := unresolvedPlaceholders(proposal)
	if len(placeholders) > 0 {
		lines = append(lines, "", defaultStyles.HotkeyTag.Render(i18n.T("ui.rich.heading.values_required")))
		for _, p := range placeholders {
			desc := i18n.T("ui.plain.proposal.value_required_default")
			if p.Description != nil && *p.Description != "" {
				desc = *p.Description
			}
			lines = append(lines, defaultStyles.Token.Render("<"+p.Name+">")+" "+desc)
		}
	}

	if len(notes) > 0 {
		lines = append(lines, "", defaultStyles.HotkeyTag.Render(i18n.T("ui.rich.heading.follow_up_answers")))
		for _, n := range notes {
			lines = append(lines, defaultStyles.HotkeyTag.Render("Q ")+n.Question)
			lines = append(lines, defaultStyles.HotkeyTag.Render("A ")+n.Answer)
		}
	}

	if len(proposal.Alternatives) > 0 {
		lines = append(lines, "", defaultStyles.HotkeyTag.Render(i18n.T("ui.rich.heading.alternatives")))
		for i, a := range proposal.Alternatives {
			label := strconv.Itoa(i+1) + ". " + defaultStyles.Command.Render(a.Command)
			lines = append(lines, label)
			if a.Label != "" {
				lines = append(lines, "   "+defaultStyles.Muted.Render(a.Label))
			}
		}
	}

	pane := defaultStyles.Panel.Width(width)
	return pane.Render(lipgloss.JoinVertical(lipgloss.Left, lines...))
}

func buildClassificationPane(result *classifier.Result, placeholdersPending bool) string {
	if result == nil && !placeholdersPending {
		return ""
	}
	heading := defaultStyles.Heading.Render(i18n.T("ui.rich.heading.classification"))
	if result == nil {
		body := []string{
			heading,
			i18n.T("ui.rich.label.classification_pending"),
			defaultStyles.Muted.Render(i18n.T("ui.rich.label.fill_required_first")),
		}
		return defaultStyles.SafetyPane.Width(contentWidth(classificationPaneWidth, defaultStyles.SafetyPane)).Render(lipgloss.JoinVertical(lipgloss.Left, body...))
	}

	verdictStr := string(result.Verdict)
	verdictBadge := lipgloss.NewStyle().Foreground(verdictColor(verdictStr)).Bold(true).
		Render(strings.ToUpper(verdictStr))
	lines := []string{heading + "  " + verdictBadge}
	lines = append(lines, defaultStyles.HotkeyTag.Render(i18n.T("ui.rich.label.native"))+"  "+strings.ToUpper(string(result.Native.Verdict)))
	if len(result.Native.Findings) == 0 {
		lines[len(lines)-1] += defaultStyles.Muted.Render(" · " + i18n.T("ui.rich.label.no_issues"))
	} else if len(result.Native.Findings) == 1 {
		lines = append(lines, i18n.T("ui.rich.label.findings_one", len(result.Native.Findings)))
	} else {
		lines = append(lines, i18n.T("ui.rich.label.findings_many", len(result.Native.Findings)))
	}
	for _, f := range result.Native.Findings {
		ruleStyle := lipgloss.NewStyle().Foreground(severityColor(string(f.Severity)))
		lines = append(lines, ruleStyle.Render(f.RuleID), defaultStyles.Muted.Render(f.Message))
	}
	if result.Native.Source != "" && result.Native.Source != "native" {
		lines = append(lines, defaultStyles.Muted.Render(i18n.T("ui.rich.label.source")+" "+result.Native.Source))
	}
	if result.NativeError != "" {
		lines = append(lines, defaultStyles.Muted.Render(renderClassificationText(result.NativeError)))
	}
	if result.LLM != nil {
		lines = append(lines,
			defaultStyles.HotkeyTag.Render(i18n.T("ui.rich.label.llm"))+"  "+strings.ToUpper(string(result.LLM.Outcome))+
				defaultStyles.Muted.Render(" · "+i18n.T("ui.rich.label.risk")+" "+strings.ToUpper(string(result.LLM.RiskLevel))),
			i18n.T("ui.rich.label.authorization")+" "+strings.ToUpper(string(result.LLM.Authorization)),
			defaultStyles.Muted.Render(renderClassificationText(result.LLM.Rationale)),
		)
	} else {
		lines = append(lines, defaultStyles.HotkeyTag.Render(i18n.T("ui.rich.label.llm"))+"  "+i18n.T("ui.rich.label.unavailable"))
	}
	if result.LLMError != "" {
		lines = append(lines, defaultStyles.Muted.Render(renderClassificationText(result.LLMError)))
	}
	for _, finding := range result.PolicyFindings {
		lines = append(lines, defaultStyles.Muted.Render(i18n.T("ui.rich.label.policy")+" "+finding.Code))
	}
	if result.Verdict == classifier.VerdictBlock {
		lines = append(lines, lipgloss.NewStyle().Foreground(colorBlock).Render(i18n.T("ui.rich.label.block_notice")))
	}
	if result.Verdict == classifier.VerdictError {
		lines = append(lines, lipgloss.NewStyle().Foreground(colorBlock).Render(i18n.T("ui.rich.label.classification_error")))
	}
	return defaultStyles.SafetyPane.Width(contentWidth(classificationPaneWidth, defaultStyles.SafetyPane)).Render(lipgloss.JoinVertical(lipgloss.Left, lines...))
}

// RenderAnswer is the rich analogue of plain.RenderAnswer. flow.go invokes
// this through runtime.AnswerRenderer.
func RenderAnswer(width int, answer *llm.AnswerResponse) string {
	fw := frameWidth(width)
	parts := []string{
		RenderHeader(),
		"",
		defaultStyles.Heading.Render(i18n.T("ui.rich.heading.answer")),
		answer.Answer,
	}
	if answer.InputSummary != nil && *answer.InputSummary != "" {
		parts = append(parts, "", defaultStyles.Muted.Render(*answer.InputSummary))
	}
	if len(answer.Citations) > 0 {
		parts = append(parts, "", defaultStyles.Heading.Render(i18n.T("ui.rich.heading.citations")))
		for _, c := range answer.Citations {
			parts = append(parts, "  "+c)
		}
	}
	if len(answer.Warnings) > 0 {
		parts = append(parts, "", defaultStyles.Heading.Render(i18n.T("ui.rich.heading.warnings")))
		for _, w := range answer.Warnings {
			parts = append(parts, lipgloss.NewStyle().Foreground(colorWarn).Render("  "+w))
		}
	}
	return defaultStyles.Frame.Width(contentWidth(fw, defaultStyles.Frame)).Render(lipgloss.JoinVertical(lipgloss.Left, parts...))
}

// formatBytes is duplicated from plain.FormatBytes to avoid an import cycle.
func formatBytes(b int) string {
	if b < 1024 {
		return strconv.Itoa(b) + " B"
	}
	if b < 1024*1024 {
		return strconv.FormatFloat(float64(b)/1024.0, 'f', 1, 64) + " KB"
	}
	return strconv.FormatFloat(float64(b)/(1024.0*1024.0), 'f', 1, 64) + " MB"
}

func renderClassificationText(value string) string {
	const maxBytes = 160
	value = redact.Text(value)
	if len(value) <= maxBytes {
		return value
	}
	return strings.TrimSpace(redact.TruncateUTF8(value, maxBytes-len("…"))) + "…"
}
