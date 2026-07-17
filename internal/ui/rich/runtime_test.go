package rich

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/safety"
)

func TestBuildRichPromptIOSplitsProposalAndDecisionSummary(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	built := BuildRichPromptIO(BuildOptions{
		Stdin:       bytes.NewBuffer(nil),
		Stdout:      &stdout,
		Stderr:      &stderr,
		StdinIsTTY:  true,
		StdoutIsTTY: true,
		StderrIsTTY: true,
		Width:       120,
	})

	require.Equal(t, "rich", built.Mode)
	preview := built.ProposalRenderer(sampleProposal(), nil)
	summary := built.Renderer(sampleProposal(), richClassification("allow", safetyAllow()), nil)
	require.Contains(t, preview, "neoask")
	require.Contains(t, preview, "ls -la")
	require.NotContains(t, preview, `ask "list files"`)
	require.Contains(t, summary, "Ready to run")
	require.NotContains(t, summary, "ls -la")
}

func safetyAllow() safety.SafetyCheckResult {
	return safety.SafetyCheckResult{Verdict: safety.VerdictAllow}
}
