package rich

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/ask"
	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/executor"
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
	out := ansi.Strip(RenderProposal(120, "list files", sampleProposal(), result, nil, nil))

	require.Contains(t, out, "neoask")
	require.Contains(t, out, "❯ ls -la | sort")
	require.Contains(t, out, i18n.T("ui.shared.verdict.headline.allow"))
	require.Contains(t, out, "native allow · llm allow · auth medium")
	require.Contains(t, out, `$ neoask "list files"`)
	require.NotContains(t, out, "┌")
	require.Less(t, strings.Index(out, "❯ ls -la"), strings.Index(out, i18n.T("ui.shared.verdict.headline.allow")))
}

func TestRenderProposalWarnExplainsNativePrecedence(t *testing.T) {
	result := richClassification(classifier.VerdictWarn, safety.SafetyCheckResult{
		Verdict: safety.VerdictWarn,
		Source:  "native",
		Findings: []safety.SafetyFinding{
			{RuleID: "find_exec", Severity: safety.SeverityMedium, Message: "find -exec invokes another command"},
		},
	})
	out := ansi.Strip(RenderProposal(120, "list files", sampleProposal(), result, nil, nil))

	require.Contains(t, out, "▲ "+i18n.T("ui.shared.verdict.headline.warn"))
	require.Contains(t, out, "native warn · llm allow · auth medium")
	require.Contains(t, out, "find -exec invokes another command")
	require.NotContains(t, out, i18n.T("ui.rich.policy.native_precedence"))
	require.Contains(t, ansi.Strip(RenderClassificationDetails(120, result)), i18n.T("ui.rich.policy.native_precedence"))
}

func TestRenderProposalBlockShowsBlockNotice(t *testing.T) {
	result := richClassification(classifier.VerdictBlock, safety.SafetyCheckResult{Verdict: safety.VerdictBlock})
	out := ansi.Strip(RenderProposal(100, "remove files", sampleProposal(), result, nil, nil))

	require.Contains(t, out, i18n.T("ui.shared.verdict.headline.block"))
	require.Contains(t, out, i18n.T("ui.shared.verdict.frame.block"))
	require.Contains(t, out, i18n.T("ui.shared.numeric_confirmation"))
}

func TestNarrowDecisionSummaryDefersEngineMetricsToDetails(t *testing.T) {
	result := richClassification(classifier.VerdictWarn, safety.SafetyCheckResult{
		Verdict:  safety.VerdictWarn,
		Findings: []safety.SafetyFinding{{RuleID: "find_exec", Severity: safety.SeverityMedium, Message: "find -exec invokes du"}},
	})
	out := ansi.Strip(RenderDecisionSummary(72, result, false))

	require.Contains(t, out, i18n.T("ui.shared.verdict.headline.warn"))
	require.Contains(t, out, "find -exec invokes du")
	require.Contains(t, out, i18n.T("ui.rich.detail.hint"))
	require.NotContains(t, out, "native warn")
}

func TestAlternativeAndEditPresentationsKeepTheNewCommandPrimary(t *testing.T) {
	proposal := sampleProposal()
	alternative := ansi.Strip(RenderProposalPreview(100, "find large files", proposal, nil, nil, &ask.CommandChange{Kind: "alternative", PreviousCommand: "find . -exec du {} +"}))
	edited := ansi.Strip(RenderProposalPreview(100, "list files", proposal, nil, nil, &ask.CommandChange{Kind: "edit", PreviousCommand: "ls"}))

	require.Contains(t, alternative, i18n.T("ui.rich.label.original"))
	require.Contains(t, alternative, "✕ find . -exec du {} +")
	require.Contains(t, alternative, i18n.T("ui.rich.label.alternative"))
	require.Contains(t, edited, "✎ Edited:")
}

func TestRenderExecutionResultShowsCompactOutcome(t *testing.T) {
	start := time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC)
	end := start.Add(1200 * time.Millisecond)
	exitCode := 0
	out := ansi.Strip(RenderExecutionResult(100, &executor.ExecutionResult{
		ExitCode: &exitCode, StartedAt: start.Format(time.RFC3339Nano), EndedAt: end.Format(time.RFC3339Nano),
	}))

	require.Contains(t, out, "●")
	require.Contains(t, out, "Completed · exit code 0 · 1.2s")
	require.NotContains(t, out, "Executed command")
}

func TestRenderProposalStaysWithinTerminalWidth(t *testing.T) {
	proposal := sampleProposal()
	proposal.Explanation = strings.Repeat("현재 폴더를 안전하게 확인합니다. ", 8)
	result := richClassification(classifier.VerdictAllow, safety.SafetyCheckResult{Verdict: safety.VerdictAllow})
	result.LLM.Rationale = strings.Repeat("This is a read-only command with no destructive side effects. ", 20)

	for _, width := range []int{60, 80, 100, 120, 160} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			out := ansi.Strip(RenderProposal(width, "현재 폴더의 파일목록보기", proposal, result, nil, nil))
			for _, line := range strings.Split(out, "\n") {
				require.LessOrEqual(t, lipgloss.Width(line), width)
			}
		})
	}
}

func TestKoreanRenderStaysWithinTerminalWidth(t *testing.T) {
	require.NoError(t, i18n.Load("ko"))
	t.Cleanup(func() { require.NoError(t, i18n.Load("en")) })
	proposal := sampleProposal()
	proposal.Explanation = strings.Repeat("현재 디렉터리를 안전하게 확인합니다. ", 5)
	result := richClassification(classifier.VerdictWarn, safety.SafetyCheckResult{Verdict: safety.VerdictWarn})

	out := ansi.Strip(RenderProposal(60, "현재 폴더에서 큰 파일을 찾아줘", proposal, result, nil, nil))
	for _, line := range strings.Split(out, "\n") {
		require.LessOrEqual(t, lipgloss.Width(line), 60)
	}
	require.Contains(t, out, "요청")
	require.Contains(t, out, "실행 전 검토하세요")
}

func TestAllowSummaryDefersRationaleToDetails(t *testing.T) {
	result := richClassification(classifier.VerdictAllow, safety.SafetyCheckResult{Verdict: safety.VerdictAllow})
	result.LLM.Rationale = strings.Repeat("read-only rationale ", 18) + "decisive ending"

	summary := ansi.Strip(RenderDecisionSummary(100, result, false))
	details := ansi.Strip(RenderClassificationDetails(100, result))

	require.NotContains(t, summary, "read-only rationale")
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
	out := ansi.Strip(RenderProposal(80, "clone", proposal, nil, nil, nil))

	require.Contains(t, out, "<REPO_URL>")
	require.Contains(t, out, i18n.T("ui.shared.verdict.headline.pending"))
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

func TestExecutionStatusShowsSignal(t *testing.T) {
	out := ansi.Strip(RenderExecutionResult(80, &executor.ExecutionResult{Signal: "SIGINT"}))
	require.Contains(t, out, "Stopped by SIGINT")
	require.NotContains(t, out, "exit code")
}

func TestCompactTextGivesEveryLanguageTheSameSpace(t *testing.T) {
	korean := compactText(strings.Repeat("이 명령은 파일을 삭제합니다 ", 40), 220)
	english := compactText(strings.Repeat("this command removes files ", 40), 220)
	require.InDelta(t, ansi.StringWidth(english), ansi.StringWidth(korean), 2)
	require.True(t, strings.HasSuffix(korean, "…"))
	require.Equal(t, "짧은 설명", compactText("짧은 설명", 220))
}

func TestPrimaryTextUsesTheTerminalForeground(t *testing.T) {
	require.Equal(t, "ls -la", RenderCommand("ls -la"))
}
