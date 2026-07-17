package rich

import (
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/safety"
)

func sampleProposal() *llm.CommandProposal {
	return &llm.CommandProposal{
		Intent:      "list files",
		Command:     "ls -la | sort",
		Explanation: "list everything",
		Alternatives: []llm.CommandAlternative{
			{Label: "long form", Command: "ls --all -l"},
		},
	}
}

func TestRenderProposalUsesSingleColumnDecisionSheet(t *testing.T) {
	result := richClassification(classifier.VerdictAllow, safety.SafetyCheckResult{
		Verdict: safety.VerdictAllow,
		Source:  "native",
	})
	out := RenderProposal(120, "list files", sampleProposal(), result, nil, nil)

	require.Contains(t, out, "neoask")
	require.Contains(t, out, "❯ ls -la | sort")
	require.Contains(t, out, i18n.T("ui.rich.verdict.allow"))
	require.Contains(t, out, "Native ALLOW · LLM ALLOW · LLM Risk LOW · Auth MEDIUM")
	require.NotContains(t, out, `ask "list files"`)
	require.NotContains(t, out, "┌")
	require.Less(t, strings.Index(out, "❯ ls -la"), strings.Index(out, "ALLOW"))
}

func TestRenderProposalWarnExplainsNativePrecedence(t *testing.T) {
	result := richClassification(classifier.VerdictWarn, safety.SafetyCheckResult{
		Verdict: safety.VerdictWarn,
		Source:  "native",
		Findings: []safety.SafetyFinding{
			{RuleID: "find_exec", Severity: safety.SeverityMedium, Message: "find -exec invokes another command"},
		},
	})
	out := RenderProposal(120, "list files", sampleProposal(), result, nil, nil)

	require.Contains(t, out, "▲ "+i18n.T("ui.rich.verdict.warn"))
	require.Contains(t, out, "Native WARN · LLM ALLOW · LLM Risk LOW · Auth MEDIUM")
	require.Contains(t, out, "find -exec invokes another command")
	require.Contains(t, out, i18n.T("ui.rich.policy.native_precedence"))
}

func TestRenderProposalBlockShowsBlockNotice(t *testing.T) {
	result := richClassification(classifier.VerdictBlock, safety.SafetyCheckResult{Verdict: safety.VerdictBlock})
	out := RenderProposal(100, "remove files", sampleProposal(), result, nil, nil)

	require.Contains(t, out, "BLOCK")
	require.Contains(t, out, i18n.T("ui.rich.label.block_notice"))
}

func TestRenderProposalStaysWithinTerminalWidth(t *testing.T) {
	proposal := sampleProposal()
	proposal.Explanation = strings.Repeat("현재 폴더를 안전하게 확인합니다. ", 8)
	result := richClassification(classifier.VerdictAllow, safety.SafetyCheckResult{Verdict: safety.VerdictAllow})
	result.LLM.Rationale = strings.Repeat("This is a read-only command with no destructive side effects. ", 20)

	for _, width := range []int{60, 80, 100, 120, 160} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			out := RenderProposal(width, "현재 폴더의 파일목록보기", proposal, result, nil, nil)
			for _, line := range strings.Split(out, "\n") {
				require.LessOrEqual(t, lipgloss.Width(line), width)
			}
		})
	}
}

func TestSummaryBoundsRationaleAndDetailsRevealIt(t *testing.T) {
	result := richClassification(classifier.VerdictAllow, safety.SafetyCheckResult{Verdict: safety.VerdictAllow})
	result.LLM.Rationale = strings.Repeat("read-only rationale ", 18) + "decisive ending"

	summary := RenderDecisionSummary(100, result, false)
	details := RenderClassificationDetails(100, result)

	require.Contains(t, summary, "…")
	require.NotContains(t, summary, "decisive ending")
	require.Contains(t, details, "decisive ending")
	require.Contains(t, details, i18n.T("ui.rich.detail.llm"))
	normalizedDetails := strings.Join(strings.Fields(details), " ")
	require.Contains(t, normalizedDetails, "Risk LOW")
	require.Contains(t, normalizedDetails, "Authorization MEDIUM")
}

func TestPendingPlaceholderHasNoSafetyVerdict(t *testing.T) {
	proposal := sampleProposal()
	proposal.Command = "git clone <REPO_URL>"
	out := RenderProposal(80, "clone", proposal, nil, nil, nil)

	require.Contains(t, out, "<REPO_URL>")
	require.Contains(t, out, i18n.T("ui.rich.verdict.pending"))
	require.NotContains(t, out, "ALLOW")
}

func richClassification(verdict classifier.Verdict, native safety.SafetyCheckResult) *classifier.Result {
	return &classifier.Result{
		Verdict: verdict,
		Native:  native,
		LLM: &classifier.Assessment{
			RiskLevel: classifier.RiskLow, Authorization: classifier.AuthorizationMedium,
			Outcome: classifier.OutcomeAllow, Rationale: "read-only command",
		},
	}
}
