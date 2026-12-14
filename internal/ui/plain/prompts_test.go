package plain_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/ask"
	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/redact"
	"github.com/hwasub/neoask/internal/ui/plain"
)

// On a warn verdict the default option is "safer alternative" rather than
// "Run". The selectChoice prompt must echo the chosen default so a user
// hitting Enter knows what they're committing to.
func TestDecisionPromptEchoesWarnDefaultLabel(t *testing.T) {
	in := strings.NewReader("\n") // hit Enter — accept default.
	var out bytes.Buffer
	p := plain.New(in, &out)

	proposal := &llm.CommandProposal{
		Intent: "remove", Command: "rm -rf foo", ExecutionMode: "argv", Explanation: "x",
	}
	result := &classifier.Result{Verdict: classifier.VerdictWarn}

	_, err := p.Decision(context.Background(), result, proposal, ask.DecisionContext{})
	require.NoError(t, err)

	rendered := out.String()
	assert.Contains(t, rendered, "default = Ask for safer alternative",
		"expected the warn-verdict default label to be echoed in the prompt; got:\n%s", rendered)
	// And the user sees the run option further down — but NOT as the default.
	assert.NotContains(t, rendered, "default = Run")
}

// The Edit prompt renders the current command on its own indented line so
// long or multi-line commands don't wrap into the prompt cue.
func TestEditPromptRendersCurrentOnSeparateLine(t *testing.T) {
	long := strings.Repeat("a", 250)
	in := strings.NewReader("\n") // accept unchanged.
	var out bytes.Buffer
	p := plain.New(in, &out)

	got, err := p.Edit(context.Background(), long)
	require.NoError(t, err)
	assert.Equal(t, long, got)

	rendered := out.String()
	// The current command should appear indented on its own line, NOT inside
	// a "[" + "]: " bracket pair next to the heading.
	assert.NotContains(t, rendered, "Edit command [")
	assert.Contains(t, rendered, "Current:")
	assert.Contains(t, rendered, "  "+long+"\n",
		"current command should be indented on its own line; got:\n%s", rendered)
	assert.True(t, strings.HasSuffix(rendered, "> "), "input cue should be the trailing fragment")
}

// On an allow verdict the default IS "Run" — same prompt format, different
// echoed label.
func TestDecisionPromptEchoesAllowDefaultLabel(t *testing.T) {
	in := strings.NewReader("\n")
	var out bytes.Buffer
	p := plain.New(in, &out)

	proposal := &llm.CommandProposal{
		Intent: "list", Command: "ls", ExecutionMode: "argv", Explanation: "x",
	}
	result := &classifier.Result{Verdict: classifier.VerdictAllow}

	_, err := p.Decision(context.Background(), result, proposal, ask.DecisionContext{})
	require.NoError(t, err)

	rendered := out.String()
	assert.Contains(t, rendered, "default = Run")
}

func TestHighRiskConfirmationStaysOpenUntilExactNumber(t *testing.T) {
	in := strings.NewReader("18\n41\n")
	var out bytes.Buffer
	p := plain.New(in, &out)

	result, err := p.ConfirmHighRisk(context.Background(), nil, nil, ask.ConfirmationChallenge{
		Expected: "41",
		Choices:  []string{"18", "41", "76"},
	})
	require.NoError(t, err)
	require.True(t, result.Confirmed)
	require.Equal(t, ask.ConfirmationTyped, result.Method)
	assert.Contains(t, out.String(), "Approval code: <41>")
	assert.Contains(t, out.String(), "[18] [41] [76]")
	assert.Contains(t, out.String(), "did not match")
}

func TestSecretDisclosureSelectsSpecificFinding(t *testing.T) {
	in := strings.NewReader("1\n")
	var out bytes.Buffer
	p := plain.New(in, &out)
	request := ask.SecretDisclosureRequest{
		Provider: "openai-compatible",
		Model:    "test-model",
		Findings: []redact.Finding{{Kind: redact.FindingHighEntropy, Confidence: "medium", Fingerprint: "fp_12345678", Masked: "abcd…wxyz (32)"}},
	}

	selection, err := p.SelectSecretDisclosure(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, []string{"fp_12345678"}, selection.ApprovedFingerprints)
	assert.Contains(t, out.String(), "Enter = redact all")
}

func TestSecretDisclosureConfirmationUsesNumericChallenge(t *testing.T) {
	in := strings.NewReader("18\n41\n")
	var out bytes.Buffer
	p := plain.New(in, &out)
	request := ask.SecretDisclosureRequest{Provider: "openai-compatible", Model: "test-model"}
	selected := []redact.Finding{{Fingerprint: "fp_12345678"}}

	result, err := p.ConfirmSecretDisclosure(context.Background(), request, selected, ask.ConfirmationChallenge{
		Expected: "41",
		Choices:  []string{"18", "41", "76"},
	})
	require.NoError(t, err)
	require.True(t, result.Confirmed)
	require.Equal(t, ask.ConfirmationTyped, result.Method)
	assert.Contains(t, out.String(), "sent to the configured LLM provider")
}

func TestInteractiveCopyRequestsClipboardThenReturnsToDecision(t *testing.T) {
	var out bytes.Buffer
	p := plain.NewInteractive(strings.NewReader("5\n6\n"), &out)
	decision, err := p.Decision(context.Background(), &classifier.Result{Verdict: classifier.VerdictAllow}, &llm.CommandProposal{Command: "pwd"}, ask.DecisionContext{})
	require.NoError(t, err)
	require.Equal(t, ask.DecisionCancel, decision.Type)
	require.Contains(t, out.String(), "\x1b]52;c;cHdk\x07")
	require.Contains(t, out.String(), "Copy requested")
	require.Equal(t, 2, strings.Count(out.String(), "5) Copy command"))
}

func TestNonInteractiveCancelNeverCopies(t *testing.T) {
	var out bytes.Buffer
	p := plain.New(strings.NewReader("5\n"), &out)
	decision, err := p.Decision(context.Background(), &classifier.Result{Verdict: classifier.VerdictAllow}, &llm.CommandProposal{Command: "pwd"}, ask.DecisionContext{})
	require.NoError(t, err)
	require.Equal(t, ask.DecisionCancel, decision.Type)
	require.NotContains(t, out.String(), "\x1b]52")
	require.NotContains(t, out.String(), "Copy command")
}

func TestAlternativePromptRetainsWarnDefault(t *testing.T) {
	var out bytes.Buffer
	p := plain.New(strings.NewReader("\n"), &out)
	decision, err := p.Decision(context.Background(), &classifier.Result{Verdict: classifier.VerdictWarn}, &llm.CommandProposal{Command: "pwd"}, ask.DecisionContext{CanGoBack: true})
	require.NoError(t, err)
	require.Equal(t, ask.DecisionSaferAlternative, decision.Type)
	require.Contains(t, out.String(), "Ask a follow-up")
	require.Contains(t, out.String(), "Return to original command")
}
