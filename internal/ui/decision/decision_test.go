package decision

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/ask"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/safety"
)

func TestBlockChoicesDoNotIncludeRun(t *testing.T) {
	choices := Choices(&safety.SafetyCheckResult{Verdict: safety.VerdictBlock}, &llm.CommandProposal{})
	for _, c := range choices {
		assert.NotEqual(t, ask.DecisionRun, c.Value)
	}
}

func TestWarnDefaultIsSaferAlternative(t *testing.T) {
	choices := Choices(&safety.SafetyCheckResult{Verdict: safety.VerdictWarn}, &llm.CommandProposal{})
	require.NotEmpty(t, choices)
	assert.Equal(t, ask.DecisionSaferAlternative, choices[0].Value)
}

func TestAllowDefaultIsRun(t *testing.T) {
	choices := Choices(&safety.SafetyCheckResult{Verdict: safety.VerdictAllow}, &llm.CommandProposal{})
	require.NotEmpty(t, choices)
	assert.Equal(t, ask.DecisionRun, choices[0].Value)
}
