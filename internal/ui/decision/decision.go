package decision

import (
	"github.com/hwasub/neoask/internal/ask"
	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
)

type Choice struct {
	Label string
	Value ask.DecisionType
}

type Options struct {
	CanGoBack bool
}

func Choices(result *classifier.Result, proposal *llm.CommandProposal, options Options) []Choice {
	suggestion := suggestionChoices(proposal)
	verdict := classifier.VerdictAllow
	if result != nil {
		verdict = result.Verdict
	}
	if options.CanGoBack && verdict != classifier.VerdictError {
		return []Choice{
			{Label: i18n.T("ui.shared.decision.run"), Value: ask.DecisionRun},
			{Label: i18n.T("ui.shared.decision.edit"), Value: ask.DecisionEdit},
			{Label: i18n.T("ui.shared.decision.back"), Value: ask.DecisionBack},
			{Label: i18n.T("ui.shared.decision.cancel"), Value: ask.DecisionCancel},
		}
	}
	switch verdict {
	case classifier.VerdictAllow:
		return concat(
			[]Choice{
				{Label: i18n.T("ui.shared.decision.run"), Value: ask.DecisionRun},
				{Label: i18n.T("ui.shared.decision.edit"), Value: ask.DecisionEdit},
				{Label: i18n.T("ui.shared.decision.safer_alternative"), Value: ask.DecisionSaferAlternative},
			},
			suggestion,
			[]Choice{
				{Label: i18n.T("ui.shared.decision.follow_up"), Value: ask.DecisionFollowUp},
				{Label: i18n.T("ui.shared.decision.cancel"), Value: ask.DecisionCancel},
			},
		)
	case classifier.VerdictWarn:
		return concat(
			[]Choice{
				{Label: i18n.T("ui.shared.decision.run"), Value: ask.DecisionRun},
				{Label: i18n.T("ui.shared.decision.edit"), Value: ask.DecisionEdit},
				{Label: i18n.T("ui.shared.decision.safer_alternative"), Value: ask.DecisionSaferAlternative},
			},
			suggestion,
			[]Choice{
				{Label: i18n.T("ui.shared.decision.follow_up"), Value: ask.DecisionFollowUp},
				{Label: i18n.T("ui.shared.decision.cancel"), Value: ask.DecisionCancel},
			},
		)
	case classifier.VerdictBlock:
		return concat(
			[]Choice{
				{Label: i18n.T("ui.shared.decision.run"), Value: ask.DecisionRun},
				{Label: i18n.T("ui.shared.decision.edit"), Value: ask.DecisionEdit},
				{Label: i18n.T("ui.shared.decision.safer_alternative"), Value: ask.DecisionSaferAlternative},
			},
			suggestion,
			[]Choice{
				{Label: i18n.T("ui.shared.decision.follow_up"), Value: ask.DecisionFollowUp},
				{Label: i18n.T("ui.shared.decision.cancel"), Value: ask.DecisionCancel},
			},
		)
	default:
		return []Choice{
			{Label: i18n.T("ui.shared.decision.retry_classification"), Value: ask.DecisionRetryClassification},
			{Label: i18n.T("ui.shared.decision.edit"), Value: ask.DecisionEdit},
			{Label: i18n.T("ui.shared.decision.follow_up"), Value: ask.DecisionFollowUp},
			{Label: i18n.T("ui.shared.decision.cancel"), Value: ask.DecisionCancel},
		}
	}
}

func DefaultIndex(result *classifier.Result, choices []Choice, options Options) int {
	preferred := ask.DecisionRun
	if result != nil {
		switch result.Verdict {
		case classifier.VerdictWarn, classifier.VerdictBlock:
			preferred = ask.DecisionSaferAlternative
			if options.CanGoBack {
				preferred = ask.DecisionBack
			}
		case classifier.VerdictError:
			preferred = ask.DecisionRetryClassification
		}
	}
	for index, choice := range choices {
		if choice.Value == preferred {
			return index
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
