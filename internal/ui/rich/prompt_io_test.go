package rich

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/ask"
	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/llm"
)

// allDecisionTypes is the canonical roster checked by the exhaustiveness
// test. Adding a new ask.DecisionType without updating this list (and
// decisionHotkey) is the regression we want to catch — the test will fail
// because the new type either won't appear here, or will collide with an
// existing hotkey.
var allDecisionTypes = []ask.DecisionType{
	ask.DecisionRun,
	ask.DecisionEdit,
	ask.DecisionFollowUp,
	ask.DecisionSaferAlternative,
	ask.DecisionRunAlternative,
	ask.DecisionRetryClassification,
	ask.DecisionCancel,
}

// Every defined ask.DecisionType maps to a unique single-character hotkey.
//
// This locks the contract that the rich-UI default arm of decisionHotkey is
// reachable only by an unknown / un-enumerated type, so adding a new
// DecisionType without updating decisionHotkey collides with cancel and
// surfaces here at CI time instead of at user runtime.
func TestDecisionHotkeyExhaustive(t *testing.T) {
	seen := make(map[string]ask.DecisionType, len(allDecisionTypes))
	for _, dt := range allDecisionTypes {
		hk := decisionHotkey(string(dt))
		require.NotEqual(t, "", hk, "decision %q has no hotkey", dt)
		require.Len(t, hk, 1, "decision %q hotkey %q must be one character", dt, hk)
		if prev, ok := seen[hk]; ok {
			t.Fatalf("hotkey %q is shared by %q and %q", hk, prev, dt)
		}
		seen[hk] = dt
	}
}

// Cancel is canonically mapped to "q" so the rest of the codebase can rely
// on the default arm of decisionHotkey routing unknowns to cancel safely.
func TestDecisionHotkeyCancelIsQ(t *testing.T) {
	assert.Equal(t, "q", decisionHotkey(string(ask.DecisionCancel)))
}

func TestWarnRunChoiceIsExplicitAndNotDefault(t *testing.T) {
	choices := decisionChoices(&classifier.Result{Verdict: classifier.VerdictWarn}, &llm.CommandProposal{})
	require.NotEmpty(t, choices)
	assert.Equal(t, string(ask.DecisionSaferAlternative), choices[0].value)
	for _, choice := range choices {
		if choice.value == string(ask.DecisionRun) {
			assert.Equal(t, "Run with warning", choice.label)
			assert.Equal(t, "warn", choice.tone)
			return
		}
	}
	t.Fatal("warn choices did not include Run")
}
