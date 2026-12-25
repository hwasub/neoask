package rich

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/ask"
	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/redact"
	decisionpolicy "github.com/hwasub/neoask/internal/ui/decision"
	"github.com/hwasub/neoask/internal/ui/rich/screens"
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
	decisionpolicy.Copy,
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
	defaultIndex := decisionpolicy.DefaultIndex(result, policyChoices)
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

func TestAlternativeActionsByKeyboardAndMouse(t *testing.T) {
	result := &classifier.Result{Verdict: classifier.VerdictAllow}
	policy := decisionpolicy.Choices(result, &llm.CommandProposal{Command: "pwd"}, decisionpolicy.Options{CanGoBack: true, CanCopy: true})
	index := decisionpolicy.DefaultIndex(result, policy)
	view := decisionView(decisionChoices(result, policy), index)
	menu := screens.NewChoiceModel("", "title", view).WithCursor(index)
	for key, action := range map[string]ask.DecisionType{"c": decisionpolicy.Copy, "b": ask.DecisionBack, "s": ask.DecisionSaferAlternative, "f": ask.DecisionFollowUp} {
		updated, cmd := menu.Update(tea.KeyPressMsg{Text: key})
		require.Nil(t, cmd)
		selected, cmd := updated.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		require.NotNil(t, cmd)
		row := selected.(screens.ChoiceModel).SelectedIndex()
		require.Equal(t, action, policy[row].Value)
		clicked, cmd := menu.Update(tea.MouseClickMsg{X: 2, Y: row + 1, Button: tea.MouseLeft})
		require.NotNil(t, cmd)
		require.Equal(t, row, clicked.(screens.ChoiceModel).SelectedIndex())
	}
}

func TestDecisionContentPrioritizesActionAfterResize(t *testing.T) {
	require.NoError(t, i18n.Load("ko"))
	t.Cleanup(func() { require.NoError(t, i18n.Load("en")) })
	for _, verdict := range []classifier.Verdict{classifier.VerdictAllow, classifier.VerdictWarn, classifier.VerdictBlock, classifier.VerdictError} {
		proposal := sampleProposal()
		result := richClassification(verdict, safetyAllow())
		choices := decisionpolicy.Choices(result, proposal, decisionpolicy.Options{CanCopy: true})
		index := decisionpolicy.DefaultIndex(result, choices)
		menu := screens.NewChoiceModel("", "title", decisionView(decisionChoices(result, choices), index)).WithCursor(index).WithLayout(130, func(width int) (string, string) {
			return renderDecisionHeader(width, proposal, result, []ask.FollowUpNote{{Question: "why", Answer: "이유입니다"}}), RenderClassificationDetails(width, result)
		})
		for _, height := range []int{16, 24} {
			sized, _ := menu.Update(tea.WindowSizeMsg{Width: 80, Height: height})
			view := ansi.Strip(sized.View().Content)
			require.Contains(t, view, proposal.Command)
			_, headline := verdictPresentation(verdict)
			require.Contains(t, view, headline)
			require.Contains(t, view, i18n.T("ui.plain.safety.verdict."+string(verdict)))
			if height == 24 {
				require.Contains(t, view, "이유입니다")
			}
			if verdict != classifier.VerdictAllow {
				require.Contains(t, view, result.LLM.Rationale)
			}
		}
		proposal.Command = "ls -d " + strings.Repeat("한글 ", 16) + " END"
		resized, _ := menu.Update(tea.WindowSizeMsg{Width: 52, Height: 24})
		require.Contains(t, ansi.Strip(resized.View().Content), "END")
		require.LessOrEqual(t, lipgloss.Width(ansi.Strip(resized.View().Content)), 52)
	}
}
