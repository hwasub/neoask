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
	assert.Equal(t, ask.DecisionSaferAlternative, choices[DefaultIndex(&classifier.Result{Verdict: classifier.VerdictBlock}, choices, Options{})].Value)
}

func TestWarnDefaultIsSaferAlternative(t *testing.T) {
	choices := Choices(&classifier.Result{Verdict: classifier.VerdictWarn}, &llm.CommandProposal{}, Options{})
	require.NotEmpty(t, choices)
	assert.Equal(t, ask.DecisionRun, choices[0].Value)
	assert.Equal(t, ask.DecisionSaferAlternative, choices[DefaultIndex(&classifier.Result{Verdict: classifier.VerdictWarn}, choices, Options{})].Value)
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
