package rich

import (
	"bytes"
	"testing"

	"github.com/charmbracelet/x/ansi"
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
		Request:     "list files",
		Mouse:       true,
	})

	require.Equal(t, "rich", built.Mode)
	preview := ansi.Strip(built.ProposalRenderer(sampleProposal(), nil, nil))
	summary := built.Renderer(sampleProposal(), richClassification("allow", safetyAllow()), nil)
	require.Contains(t, preview, "neoask")
	require.Contains(t, preview, "ls -la")
	require.Contains(t, preview, `$ neoask "list files"`)
	require.Empty(t, summary)
	require.NotContains(t, summary, "ls -la")
}

func safetyAllow() safety.SafetyCheckResult {
	return safety.SafetyCheckResult{Verdict: safety.VerdictAllow}
}

func TestDryRunIncludesRationaleWithoutDecisionMenu(t *testing.T) {
	built := BuildRichPromptIO(BuildOptions{StdinIsTTY: true, StdoutIsTTY: true, StderrIsTTY: true, DryRun: true})
	result := richClassification("warn", safetyAllow())
	summary := built.Renderer(sampleProposal(), result, nil)
	require.Contains(t, summary, result.LLM.Rationale)
	require.Contains(t, summary, "WARN")
}
