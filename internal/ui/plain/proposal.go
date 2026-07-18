package plain

import (
	"strconv"
	"strings"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/shell"
)

// RenderProposal renders a proposal in plain (non-styled) form. Sections are
// Input, Command, Why, Values required, Follow-up answers, Alternatives, Safety.
func RenderProposal(proposal *llm.CommandProposal, result *classifier.Result, stdin *llm.StdinContext, followUpNotes []FollowUpNote) string {
	lines := []string{}

	if stdin != nil && stdin.Present {
		lines = append(lines,
			i18n.T("ui.plain.section.input"),
			Indent(stdinSummary(stdin), 2),
			"",
		)
	}

	lines = append(lines,
		i18n.T("ui.plain.section.command"),
		Indent("$ "+proposal.Command, 2),
		"",
		i18n.T("ui.plain.section.why"),
		Indent(proposal.Explanation, 2),
		"",
	)

	placeholders := placeholderDescriptors(proposal)
	if len(placeholders) > 0 {
		lines = append(lines, i18n.T("ui.plain.section.values_required"))
		for _, p := range placeholders {
			desc := i18n.T("ui.plain.proposal.value_required_default")
			if p.Description != nil {
				desc = *p.Description
			}
			lines = append(lines, Indent("<"+p.Name+"> "+desc, 2))
		}
		lines = append(lines, "")
	}

	if len(followUpNotes) > 0 {
		lines = append(lines, i18n.T("ui.plain.section.followup_answers"))
		for _, note := range followUpNotes {
			lines = append(lines,
				Indent(i18n.T("ui.plain.proposal.followup_q")+" "+note.Question, 2),
				Indent(i18n.T("ui.plain.proposal.followup_a")+" "+note.Answer, 2),
			)
		}
		lines = append(lines, "")
	}

	if len(proposal.Alternatives) > 0 {
		lines = append(lines, i18n.T("ui.plain.section.alternatives"))
		for i, a := range proposal.Alternatives {
			label := "[" + strconv.Itoa(i+1) + "] " + a.Label
			lines = append(lines, Indent(label+" $ "+a.Command, 2))
		}
		lines = append(lines, "")
	}

	if result == nil {
		lines = append(lines, renderPendingSafety(len(placeholders) > 0))
	} else {
		lines = append(lines, RenderClassification(*result))
	}
	return strings.Join(lines, "\n")
}

func renderPendingSafety(placeholdersPending bool) string {
	if placeholdersPending {
		return strings.Join([]string{
			i18n.T("ui.plain.section.safety"),
			Indent(i18n.T("ui.plain.proposal.pending_label")+" "+i18n.T("ui.shared.verdict.headline.pending"), 2),
			Indent(i18n.T("ui.shared.pending_message"), 4),
		}, "\n")
	}
	return strings.Join([]string{
		i18n.T("ui.plain.section.safety"),
		Indent(i18n.T("ui.plain.proposal.pending_label")+" "+i18n.T("ui.plain.proposal.analyzing_message"), 2),
	}, "\n")
}

func placeholderDescriptors(proposal *llm.CommandProposal) []llm.CommandPlaceholder {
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

func stdinSummary(stdin *llm.StdinContext) string {
	suffix := ""
	if stdin.Truncated {
		suffix = i18n.T("ui.plain.proposal.stdin_truncated_suffix")
	}
	return i18n.T("ui.shared.stdin_received", FormatBytes(stdin.Bytes)) + suffix
}
