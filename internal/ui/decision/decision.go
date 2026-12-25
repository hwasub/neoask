package decision

import (
	"io"
	"os"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/hwasub/neoask/internal/ask"
	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/redact"
)

type Choice struct {
	Label string
	Value ask.DecisionType
}

type Options struct {
	CanGoBack bool
	CanCopy   bool
}

const Copy ask.DecisionType = "copy"

func Choices(result *classifier.Result, proposal *llm.CommandProposal, options Options) []Choice {
	choices := make([]Choice, 0, 8)
	verdict := classifier.VerdictError
	if result != nil {
		verdict = result.Verdict
	}
	switch verdict {
	case classifier.VerdictAllow, classifier.VerdictWarn, classifier.VerdictBlock:
		choices = append(choices,
			Choice{Label: i18n.T("ui.shared.decision.run"), Value: ask.DecisionRun},
			Choice{Label: i18n.T("ui.shared.decision.edit"), Value: ask.DecisionEdit},
			Choice{Label: i18n.T("ui.shared.decision.safer_alternative"), Value: ask.DecisionSaferAlternative},
		)
		choices = append(choices, suggestionChoices(proposal)...)
	default:
		choices = append(choices,
			Choice{Label: i18n.T("ui.shared.decision.retry_classification"), Value: ask.DecisionRetryClassification},
			Choice{Label: i18n.T("ui.shared.decision.edit"), Value: ask.DecisionEdit},
		)
	}
	choices = append(choices, Choice{Label: i18n.T("ui.shared.decision.follow_up"), Value: ask.DecisionFollowUp})
	if options.CanGoBack {
		choices = append(choices, Choice{Label: i18n.T("ui.shared.decision.back"), Value: ask.DecisionBack})
	}
	if options.CanCopy && canCopy(result, proposal) {
		choices = append(choices, Choice{Label: i18n.T("ui.shared.decision.copy"), Value: Copy})
	}
	return append(choices, Choice{Label: i18n.T("ui.shared.decision.cancel"), Value: ask.DecisionCancel})
}

func canCopy(result *classifier.Result, proposal *llm.CommandProposal) bool {
	if result == nil || result.Verdict != classifier.VerdictAllow || ask.RequiresHighRiskConfirmation(result) || proposal == nil {
		return false
	}
	command := proposal.Command
	return command != "" && strings.IndexFunc(command, func(r rune) bool { return !unicode.IsPrint(r) }) < 0 &&
		len(redact.Scan(command).Findings) == 0
}

// OSC 52 has no acknowledgement from the terminal.
func RequestCopy(out io.Writer, command string) string {
	sequence := ansi.SetSystemClipboard(command)
	// GNU screen drops OSC 52 unless it is passed through in small pieces.
	// tmux may also use a screen-* TERM but handles the sequence itself.
	if strings.HasPrefix(os.Getenv("TERM"), "screen") && os.Getenv("TMUX") == "" {
		sequence = ansi.ScreenPassthrough(sequence, 76)
	}
	if _, err := io.WriteString(out, sequence); err != nil {
		return i18n.T("ui.shared.copy.failed")
	}
	return i18n.T("ui.shared.copy.requested")
}

func DefaultIndex(result *classifier.Result, choices []Choice) int {
	if result != nil && (result.Verdict == classifier.VerdictWarn || result.Verdict == classifier.VerdictBlock) {
		for index, choice := range choices {
			if choice.Value == ask.DecisionSaferAlternative {
				return index
			}
		}
	}
	return 0
}

func PlaceholderChoices(proposal *llm.CommandProposal) []Choice {
	suggestion := suggestionChoices(proposal)
	return concat(
		[]Choice{{Label: i18n.T("ui.shared.decision.fill_and_run"), Value: ask.DecisionRun}},
		suggestion,
		[]Choice{
			{Label: i18n.T("ui.shared.decision.edit"), Value: ask.DecisionEdit},
			{Label: i18n.T("ui.shared.decision.follow_up"), Value: ask.DecisionFollowUp},
			{Label: i18n.T("ui.shared.decision.cancel"), Value: ask.DecisionCancel},
		},
	)
}

func suggestionChoices(proposal *llm.CommandProposal) []Choice {
	if proposal == nil || len(proposal.Alternatives) == 0 {
		return nil
	}
	return []Choice{{Label: i18n.T("ui.shared.decision.run_alternative"), Value: ask.DecisionRunAlternative}}
}

func concat(parts ...[]Choice) []Choice {
	total := 0
	for _, p := range parts {
		total += len(p)
	}
	out := make([]Choice, 0, total)
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}
