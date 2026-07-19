package rich

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/ask"
	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/redact"
	decisionpolicy "github.com/hwasub/neoask/internal/ui/decision"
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
	ask.DecisionBack,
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
	policyChoices := decisionpolicy.Choices(&classifier.Result{Verdict: classifier.VerdictWarn}, &llm.CommandProposal{}, decisionpolicy.Options{})
	choices := decisionChoices(&classifier.Result{Verdict: classifier.VerdictWarn}, policyChoices)
	require.NotEmpty(t, choices)
	assert.Equal(t, string(ask.DecisionRun), choices[0].value)
	for _, choice := range choices {
		if choice.value == string(ask.DecisionRun) {
			assert.Equal(t, "Run", choice.label)
			assert.Equal(t, "warn", choice.tone)
			assert.True(t, choice.confirmClick)
			return
		}
	}
	t.Fatal("warn choices did not include Run")
}

func TestBlockRunChoiceShowsNumericConfirmationHint(t *testing.T) {
	result := &classifier.Result{Verdict: classifier.VerdictBlock}
	policyChoices := decisionpolicy.Choices(result, &llm.CommandProposal{}, decisionpolicy.Options{})
	choices := decisionChoices(result, policyChoices)

	require.Equal(t, string(ask.DecisionRun), choices[0].value)
	require.Equal(t, i18n.T("ui.rich.choice.confirmation_required"), choices[0].hint)
	require.Equal(t, "block", choices[0].tone)
	require.True(t, choices[0].confirmClick)
	defaultIndex := decisionpolicy.DefaultIndex(result, policyChoices, decisionpolicy.Options{})
	require.Equal(t, string(ask.DecisionSaferAlternative), choices[defaultIndex].value)
}

func TestSecretFindingSummaryContainsMetadataOnly(t *testing.T) {
	rendered := renderSecretFindings(ask.SecretDisclosureRequest{
		Provider: "openai-compatible",
		Model:    "test-model",
		Findings: []redact.Finding{{
			Kind: redact.FindingHighEntropy, Confidence: "medium",
			Fingerprint: "fp_12345678", Masked: "abcd…wxyz (32)",
		}},
	})
	require.Contains(t, rendered, "openai-compatible/test-model")
	require.Contains(t, rendered, "fp_12345678")
	require.NotContains(t, rendered, "secret-raw-value")
}
