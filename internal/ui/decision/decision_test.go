package decision

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/ask"
	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/llm"
)

func TestBlockChoicesIncludeRunBehindConfirmation(t *testing.T) {
	choices := Choices(&classifier.Result{Verdict: classifier.VerdictBlock}, &llm.CommandProposal{}, Options{})
	assert.Contains(t, choiceValues(choices), ask.DecisionRun)
	assert.Contains(t, choiceValues(choices), ask.DecisionFollowUp)
	assert.Equal(t, ask.DecisionSaferAlternative, choices[DefaultIndex(&classifier.Result{Verdict: classifier.VerdictBlock}, choices)].Value)
}

func TestWarnDefaultIsSaferAlternative(t *testing.T) {
	choices := Choices(&classifier.Result{Verdict: classifier.VerdictWarn}, &llm.CommandProposal{}, Options{})
	require.NotEmpty(t, choices)
	assert.Equal(t, ask.DecisionRun, choices[0].Value)
	assert.Equal(t, ask.DecisionSaferAlternative, choices[DefaultIndex(&classifier.Result{Verdict: classifier.VerdictWarn}, choices)].Value)
	assert.Contains(t, choiceValues(choices), ask.DecisionFollowUp)
}

func TestAllowDefaultIsRun(t *testing.T) {
	choices := Choices(&classifier.Result{Verdict: classifier.VerdictAllow}, &llm.CommandProposal{}, Options{})
	require.NotEmpty(t, choices)
	assert.Equal(t, ask.DecisionRun, choices[0].Value)
}

func TestErrorChoicesFailClosedButRemainEditable(t *testing.T) {
	choices := Choices(&classifier.Result{Verdict: classifier.VerdictError}, &llm.CommandProposal{}, Options{})
	values := choiceValues(choices)
	assert.NotContains(t, values, ask.DecisionRun)
	assert.Contains(t, values, ask.DecisionRetryClassification)
	assert.Contains(t, values, ask.DecisionEdit)
	assert.Contains(t, values, ask.DecisionFollowUp)
}

func choiceValues(choices []Choice) []ask.DecisionType {
	out := make([]ask.DecisionType, len(choices))
	for index, choice := range choices {
		out[index] = choice.Value
	}
	return out
}

func TestAlternativeDecisionsRetainActionsAndVerdictDefaults(t *testing.T) {
	proposal := &llm.CommandProposal{
		Command:      "pwd",
		Alternatives: []llm.CommandAlternative{{Command: "pwd -P"}},
	}
	for verdict, want := range map[classifier.Verdict]ask.DecisionType{
		classifier.VerdictAllow: ask.DecisionRun,
		classifier.VerdictWarn:  ask.DecisionSaferAlternative,
		classifier.VerdictBlock: ask.DecisionSaferAlternative,
		classifier.VerdictError: ask.DecisionRetryClassification,
	} {
		t.Run(string(verdict), func(t *testing.T) {
			result := &classifier.Result{Verdict: verdict}
			choices := Choices(result, proposal, Options{CanGoBack: true, CanCopy: true})
			values := choiceValues(choices)
			require.Equal(t, want, values[DefaultIndex(result, choices)])
			require.Subset(t, values, []ask.DecisionType{ask.DecisionEdit, ask.DecisionBack, ask.DecisionFollowUp, ask.DecisionCancel})
			for _, action := range []ask.DecisionType{ask.DecisionRun, ask.DecisionRunAlternative, ask.DecisionSaferAlternative} {
				if verdict == classifier.VerdictError {
					require.NotContains(t, values, action)
				} else {
					require.Contains(t, values, action)
				}
			}
			if verdict == classifier.VerdictAllow {
				require.Contains(t, values, Copy)
			} else {
				require.NotContains(t, values, Copy)
			}
		})
	}
}

func TestCopyRequiresInteractiveSingleLineWithoutSuspectedSecrets(t *testing.T) {
	result := &classifier.Result{Verdict: classifier.VerdictAllow}
	require.NotContains(t, choiceValues(Choices(result, &llm.CommandProposal{Command: "pwd"}, Options{})), Copy)
	for _, command := range []string{"pwd\n", "pwd\r", "echo \x1b[0m", "echo \u202e", "echo TOKEN=fixture"} {
		require.NotContains(t, choiceValues(Choices(result, &llm.CommandProposal{Command: command}, Options{CanCopy: true})), Copy)
	}
}
