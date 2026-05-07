package plain_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/safety"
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
	result := &safety.SafetyCheckResult{Verdict: safety.VerdictWarn, Source: "stub"}

	_, err := p.Decision(context.Background(), result, proposal)
	require.NoError(t, err)

	rendered := out.String()
	assert.Contains(t, rendered, "default = Ask for safer alternative",
		"expected the warn-verdict default label to be echoed in the prompt; got:\n%s", rendered)
	// And the user sees the run option further down — but NOT as the default.
	assert.NotContains(t, rendered, "default = Run")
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
	result := &safety.SafetyCheckResult{Verdict: safety.VerdictAllow, Source: "stub"}

	_, err := p.Decision(context.Background(), result, proposal)
	require.NoError(t, err)

	rendered := out.String()
	assert.Contains(t, rendered, "default = Run")
}
