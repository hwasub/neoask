package plain

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/safety"
)

func TestKoreanReviewUsesKoreanLabels(t *testing.T) {
	require.NoError(t, i18n.Load("ko"))
	t.Cleanup(func() { require.NoError(t, i18n.Load("en")) })
	out := RenderClassification(classifier.Result{
		Verdict: classifier.VerdictWarn,
		Native: safety.SafetyCheckResult{Verdict: safety.VerdictWarn, Source: "native", Findings: []safety.SafetyFinding{
			{RuleID: "find_exec", Severity: safety.SeverityMedium, Title: "t", Message: "m"},
		}},
		LLM: &classifier.Assessment{RiskLevel: classifier.RiskCritical, Authorization: classifier.AuthorizationUnknown, Outcome: classifier.OutcomeDeny, Rationale: "이유"},
	})
	for _, want := range []string{"매우 높음", "확인 안 됨", "거부", "[보통] find_exec"} {
		require.Contains(t, out, want)
	}
	require.NotRegexp(t, `CRITICAL|UNKNOWN|DENY|MEDIUM`, out)
}

func TestEveryReviewValueHasALabel(t *testing.T) {
	for _, risk := range []classifier.RiskLevel{classifier.RiskLow, classifier.RiskMedium, classifier.RiskHigh, classifier.RiskCritical} {
		require.True(t, i18n.Has("ui.shared.risk."+string(risk)))
	}
	for _, level := range []classifier.Authorization{classifier.AuthorizationUnknown, classifier.AuthorizationLow, classifier.AuthorizationMedium, classifier.AuthorizationHigh} {
		require.True(t, i18n.Has("ui.shared.authorization."+string(level)))
	}
	for _, outcome := range []classifier.Outcome{classifier.OutcomeAllow, classifier.OutcomeDeny} {
		require.True(t, i18n.Has("ui.shared.outcome."+string(outcome)))
	}
	for _, verdict := range []classifier.Verdict{classifier.VerdictAllow, classifier.VerdictWarn, classifier.VerdictBlock, classifier.VerdictError} {
		require.True(t, i18n.Has("ui.shared.verdict.label."+string(verdict)))
	}
}
