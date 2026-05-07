package plain

import (
	"strings"

	"github.com/sheeki03/neoask/internal/i18n"
	"github.com/sheeki03/neoask/internal/llm"
)

// RenderAnswer mirrors src/ui/answer.ts renderAnswer.
func RenderAnswer(answer *llm.AnswerResponse, stdin *llm.StdinContext) string {
	if answer == nil {
		return ""
	}
	lines := []string{}
	var inputSummary string
	if answer.InputSummary != nil {
		inputSummary = *answer.InputSummary
	} else if stdin != nil && stdin.Present {
		inputSummary = stdinSummary(stdin)
	}
	if inputSummary != "" {
		lines = append(lines, i18n.T("ui.plain.section.input"), inputSummary, "")
	}
	lines = append(lines, i18n.T("ui.plain.section.answer"), answer.Answer)
	if len(answer.Citations) > 0 {
		lines = append(lines, "", i18n.T("ui.plain.section.citations"))
		for _, c := range answer.Citations {
			lines = append(lines, "- "+c)
		}
	}
	if len(answer.Warnings) > 0 {
		lines = append(lines, "", i18n.T("ui.plain.section.warnings"))
		for _, w := range answer.Warnings {
			lines = append(lines, "- "+w)
		}
	}
	return strings.Join(lines, "\n")
}
