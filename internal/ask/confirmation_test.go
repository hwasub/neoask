package ask

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/safety"
)

func TestHighRiskConfirmationUsesRiskSpecificPhrase(t *testing.T) {
	result := &classifier.Result{
		Verdict: classifier.VerdictBlock,
		Native: safety.SafetyCheckResult{Findings: []safety.SafetyFinding{{
			RuleID: "rm_rf_path", Severity: safety.SeverityHigh,
		}}},
	}
	require.True(t, RequiresHighRiskConfirmation(result))
	require.Equal(t, "rm-rf", HighRiskConfirmationPhrase(result))
}

func TestHighLLMRiskRequiresConfirmationEvenForWarn(t *testing.T) {
	result := &classifier.Result{
		Verdict: classifier.VerdictWarn,
		LLM:     &classifier.Assessment{RiskLevel: classifier.RiskHigh},
	}
	require.True(t, RequiresHighRiskConfirmation(result))
	require.Equal(t, "run-high-risk", HighRiskConfirmationPhrase(result))
}
