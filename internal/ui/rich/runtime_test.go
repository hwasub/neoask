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
		Request:     "list files",
		Mouse:       true,
	})

	require.Equal(t, "rich", built.Mode)
	preview := built.ProposalRenderer(sampleProposal(), nil, nil)
	summary := built.Renderer(sampleProposal(), richClassification("allow", safetyAllow()), nil)
	require.Contains(t, preview, "neoask")
	require.Contains(t, preview, "ls -la")
	require.Contains(t, preview, `$ neoask "list files"`)
	require.Empty(t, summary)
	require.NotContains(t, summary, "ls -la")
}

func TestMouseRunOptionsOnlyUsesAlternateScreenWhenEnabled(t *testing.T) {
	var in bytes.Buffer
	var out bytes.Buffer
	require.Empty(t, mouseRunOptions(&in, &out, false).teaOpt)
	require.Len(t, mouseRunOptions(&in, &out, true).teaOpt, 2)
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
