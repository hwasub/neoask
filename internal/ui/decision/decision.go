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

func Choices(result *classifier.Result, proposal *llm.CommandProposal) []Choice {
	suggestion := suggestionChoices(proposal)
	verdict := classifier.VerdictAllow
	if result != nil {
		verdict = result.Verdict
	}
	switch verdict {
	case classifier.VerdictAllow:
		return concat(
			[]Choice{{Label: i18n.T("ui.plain.decision.run"), Value: ask.DecisionRun}},
			suggestion,
			[]Choice{
				{Label: i18n.T("ui.plain.decision.edit"), Value: ask.DecisionEdit},
				{Label: i18n.T("ui.plain.decision.follow_up"), Value: ask.DecisionFollowUp},
				{Label: i18n.T("ui.plain.decision.cancel"), Value: ask.DecisionCancel},
			},
		)
	case classifier.VerdictWarn:
		return concat(
			[]Choice{
				{Label: i18n.T("ui.plain.decision.safer_alternative"), Value: ask.DecisionSaferAlternative},
				{Label: i18n.T("ui.plain.decision.edit"), Value: ask.DecisionEdit},
			},
			suggestion,
			[]Choice{
				{Label: i18n.T("ui.plain.decision.follow_up"), Value: ask.DecisionFollowUp},
				{Label: i18n.T("ui.plain.decision.run"), Value: ask.DecisionRun},
				{Label: i18n.T("ui.plain.decision.cancel"), Value: ask.DecisionCancel},
			},
		)
	case classifier.VerdictBlock:
		return concat(
			[]Choice{
				{Label: i18n.T("ui.plain.decision.safer_alternative"), Value: ask.DecisionSaferAlternative},
				{Label: i18n.T("ui.plain.decision.edit"), Value: ask.DecisionEdit},
			},
			suggestion,
			[]Choice{
				{Label: i18n.T("ui.plain.decision.follow_up"), Value: ask.DecisionFollowUp},
				{Label: i18n.T("ui.plain.decision.cancel"), Value: ask.DecisionCancel},
			},
		)
	default:
		return []Choice{
			{Label: i18n.T("ui.plain.decision.retry_classification"), Value: ask.DecisionRetryClassification},
			{Label: i18n.T("ui.plain.decision.edit"), Value: ask.DecisionEdit},
			{Label: i18n.T("ui.plain.decision.follow_up"), Value: ask.DecisionFollowUp},
			{Label: i18n.T("ui.plain.decision.cancel"), Value: ask.DecisionCancel},
		}
	}
}

func PlaceholderChoices(proposal *llm.CommandProposal) []Choice {
	suggestion := suggestionChoices(proposal)
	return concat(
		[]Choice{{Label: i18n.T("ui.plain.decision.fill_and_run"), Value: ask.DecisionRun}},
		suggestion,
		[]Choice{
			{Label: i18n.T("ui.plain.decision.edit"), Value: ask.DecisionEdit},
			{Label: i18n.T("ui.plain.decision.follow_up"), Value: ask.DecisionFollowUp},
			{Label: i18n.T("ui.plain.decision.cancel"), Value: ask.DecisionCancel},
		},
	)
}

func suggestionChoices(proposal *llm.CommandProposal) []Choice {
	if proposal == nil || len(proposal.Alternatives) == 0 {
		return nil
	}
	return []Choice{{Label: i18n.T("ui.plain.decision.run_alternative"), Value: ask.DecisionRunAlternative}}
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
