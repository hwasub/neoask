package plain

import (
	"strings"

	"github.com/sheeki03/neoask/internal/i18n"
	"github.com/sheeki03/neoask/internal/llm"
	"github.com/sheeki03/neoask/internal/safety"
	"github.com/sheeki03/neoask/internal/shell"
)

// RenderProposal mirrors src/ui/proposal.ts renderProposal.
//
// Plain mode strips ANSI styling. The structure of sections (Input, Command,
// Why, Values required, Follow-up answers, Alternatives, Safety) matches the
// TS output byte-for-byte modulo color codes.
func RenderProposal(proposal *llm.CommandProposal, result *safety.SafetyCheckResult, stdin *llm.StdinContext, followUpNotes []FollowUpNote) string {
	if proposal == nil {
		return ""
	}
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
			label := "[" + indexLabel(i+1) + "] " + a.Label
			lines = append(lines, Indent(label+" $ "+a.Command, 2))
		}
		lines = append(lines, "")
	}

	if result == nil {
		lines = append(lines, renderPendingSafety())
	} else {
		lines = append(lines, RenderSafety(*result))
	}
	return strings.Join(lines, "\n")
}

func renderPendingSafety() string {
	return strings.Join([]string{
		i18n.T("ui.plain.section.safety"),
		Indent(i18n.T("ui.plain.proposal.pending_label")+" "+i18n.T("ui.plain.proposal.pending_message"), 2),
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
	return i18n.T("ui.plain.proposal.stdin_summary", FormatBytes(stdin.Bytes)) + suffix
}

func indexLabel(n int) string {
	if n <= 0 {
		return "0"
	}
	digits := []byte{}
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}
