package plain

import (
	"strings"

	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
)

func RenderAnswer(answer *llm.AnswerResponse, stdin *llm.StdinContext) string {
	lines := []string{}
	var inputSummary string
	if answer.InputSummary != nil {
		inputSummary = *answer.InputSummary
	}
	if stdin != nil && stdin.Present && (inputSummary == "" || stdin.Truncated) {
		inputSummary = strings.TrimSpace(stdinSummary(stdin) + "\n" + inputSummary)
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
