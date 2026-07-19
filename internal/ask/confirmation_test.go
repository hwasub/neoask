package ask

import (
	"io"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/safety"
)

func TestBlockRequiresHighRiskConfirmation(t *testing.T) {
	result := &classifier.Result{
		Verdict: classifier.VerdictBlock,
		Native: safety.SafetyCheckResult{Findings: []safety.SafetyFinding{{
			RuleID: "rm_rf_path", Severity: safety.SeverityHigh,
		}}},
	}
	require.True(t, RequiresHighRiskConfirmation(result))
}

func TestHighLLMRiskRequiresConfirmationEvenForWarn(t *testing.T) {
	result := &classifier.Result{
		Verdict: classifier.VerdictWarn,
		LLM:     &classifier.Assessment{RiskLevel: classifier.RiskHigh},
	}
	require.True(t, RequiresHighRiskConfirmation(result))
}

func TestNumericConfirmationChallengeHasThreeUniqueTwoDigitChoices(t *testing.T) {
	for range 100 {
		challenge, err := NewNumericConfirmationChallenge(nil)
		require.NoError(t, err)
		require.Len(t, challenge.Choices, 3)
		seen := map[string]struct{}{}
		for _, choice := range challenge.Choices {
			value, err := strconv.Atoi(choice)
			require.NoError(t, err)
			require.GreaterOrEqual(t, value, 10)
			require.LessOrEqual(t, value, 99)
			seen[choice] = struct{}{}
		}
		require.Len(t, seen, 3)
		require.Contains(t, seen, challenge.Expected)
	}
}

func TestNumericConfirmationChallengePropagatesRandomSourceError(t *testing.T) {
	_, err := NewNumericConfirmationChallenge(errorReader{})
	require.Error(t, err)
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
