package safety

import (
	"context"
	"errors"
	"testing"

	"github.com/sheeki03/neoask/internal/config"
	"github.com/stretchr/testify/require"
)

// scriptedEngine returns canned results regardless of input. If `panicMsg` is
// set, CheckCommand panics — exercises the policy-engine recover path.
type scriptedEngine struct {
	name     string
	result   SafetyCheckResult
	err      error
	panicMsg string
}

func (s *scriptedEngine) Name() string { return s.name }
func (s *scriptedEngine) IsAvailable(_ context.Context) (bool, error) {
	return true, nil
}
func (s *scriptedEngine) CheckCommand(_ context.Context, _ string) (SafetyCheckResult, error) {
	if s.panicMsg != "" {
		panic(errors.New(s.panicMsg))
	}
	return s.result, s.err
}

func newPolicy(primary, fallback SafetyEngine, fallbackEnabled bool) *PolicySafetyEngine {
	return NewPolicySafetyEngine(primary, fallback, fallbackEnabled)
}

func mkAllow() SafetyCheckResult {
	return SafetyCheckResult{Verdict: VerdictAllow, Source: "tirith", Findings: []SafetyFinding{}}
}
func mkWarn(source, ruleID string) SafetyCheckResult {
	return SafetyCheckResult{
		Verdict: VerdictWarn,
		Source:  source,
		Findings: []SafetyFinding{{
			RuleID:   ruleID,
			Severity: SeverityMedium,
			Title:    "warn",
			Message:  "warn",
		}},
	}
}
func mkBlock(source, ruleID string) SafetyCheckResult {
	return SafetyCheckResult{
		Verdict: VerdictBlock,
		Source:  source,
		Findings: []SafetyFinding{{
			RuleID:   ruleID,
			Severity: SeverityHigh,
			Title:    "blk",
			Message:  "blk",
		}},
	}
}
func mkError(source, ruleID string) SafetyCheckResult {
	return SafetyCheckResult{
		Verdict: VerdictError,
		Source:  source,
		Findings: []SafetyFinding{{
			RuleID:   ruleID,
			Severity: SeverityMedium,
			Title:    "err",
			Message:  "err",
		}},
	}
}

func TestPolicy_R1_TirithBlockWins(t *testing.T) {
	primary := &scriptedEngine{name: "tirith", result: mkBlock("tirith", "tirith_block")}
	fallback := &scriptedEngine{name: "fallback", result: mkAllow()}
	res, err := newPolicy(primary, fallback, true).CheckCommand(context.Background(), "x")
	require.NoError(t, err)
	require.Equal(t, VerdictBlock, res.Verdict)
	require.False(t, res.FallbackUsed)
}

func TestPolicy_R2_FallbackBlockOverridesAllow(t *testing.T) {
	primary := &scriptedEngine{name: "tirith", result: mkAllow()}
	fallback := &scriptedEngine{name: "fallback", result: mkBlock("fallback", "rm_rf_root")}
	res, err := newPolicy(primary, fallback, true).CheckCommand(context.Background(), "x")
	require.NoError(t, err)
	require.Equal(t, VerdictBlock, res.Verdict)
	require.True(t, res.FallbackUsed)
	require.NotEmpty(t, res.Suggestion)
}

func TestPolicy_R3_FallbackWarnPromotesAllow(t *testing.T) {
	primary := &scriptedEngine{name: "tirith", result: mkAllow()}
	fallback := &scriptedEngine{name: "fallback", result: mkWarn("fallback", "git_reset_hard")}
	res, err := newPolicy(primary, fallback, true).CheckCommand(context.Background(), "x")
	require.NoError(t, err)
	require.Equal(t, VerdictWarn, res.Verdict)
	require.True(t, res.FallbackUsed)
	require.NotEmpty(t, res.Suggestion)
}

func TestPolicy_R4_BothAllow(t *testing.T) {
	primary := &scriptedEngine{name: "tirith", result: mkAllow()}
	fallback := &scriptedEngine{name: "fallback", result: SafetyCheckResult{Verdict: VerdictAllow, Source: "fallback", Findings: []SafetyFinding{}}}
	res, err := newPolicy(primary, fallback, true).CheckCommand(context.Background(), "x")
	require.NoError(t, err)
	require.Equal(t, VerdictAllow, res.Verdict)
	require.False(t, res.FallbackUsed)
}

func TestPolicy_R5_TirithErrorFallbackBlock(t *testing.T) {
	primary := &scriptedEngine{name: "tirith", result: mkError("tirith", "tirith_unavailable")}
	fallback := &scriptedEngine{name: "fallback", result: mkBlock("fallback", "rm_rf_root")}
	res, err := newPolicy(primary, fallback, true).CheckCommand(context.Background(), "x")
	require.NoError(t, err)
	require.Equal(t, VerdictBlock, res.Verdict)
	require.True(t, res.FallbackUsed)
	require.NotNil(t, res.PrimaryError)
	require.Equal(t, VerdictError, res.PrimaryError.Verdict)
}

func TestPolicy_R6_TirithErrorFallbackWarn(t *testing.T) {
	primary := &scriptedEngine{name: "tirith", result: mkError("tirith", "tirith_unavailable")}
	fallback := &scriptedEngine{name: "fallback", result: mkWarn("fallback", "git_reset_hard")}
	res, err := newPolicy(primary, fallback, true).CheckCommand(context.Background(), "x")
	require.NoError(t, err)
	require.Equal(t, VerdictWarn, res.Verdict)
	require.True(t, res.FallbackUsed)
	require.NotNil(t, res.PrimaryError)
}

func TestPolicy_R7_TirithErrorFallbackAllowDowngradesToWarn(t *testing.T) {
	primary := &scriptedEngine{name: "tirith", result: mkError("tirith", "tirith_unavailable")}
	fallback := &scriptedEngine{name: "fallback", result: SafetyCheckResult{Verdict: VerdictAllow, Source: "fallback", Findings: []SafetyFinding{}}}
	res, err := newPolicy(primary, fallback, true).CheckCommand(context.Background(), "x")
	require.NoError(t, err)
	require.Equal(t, VerdictWarn, res.Verdict)
	require.True(t, res.FallbackUsed)
	require.Equal(t, "primary_checker_unavailable", res.Findings[0].RuleID)
}

func TestPolicy_R8_BothEnginesFail(t *testing.T) {
	primary := &scriptedEngine{name: "tirith", result: mkError("tirith", "tirith_unavailable")}
	fallback := &scriptedEngine{name: "fallback", panicMsg: "fallback exploded"}
	res, err := newPolicy(primary, fallback, true).CheckCommand(context.Background(), "x")
	require.NoError(t, err)
	require.Equal(t, VerdictError, res.Verdict)
	ids := make([]string, 0)
	for _, f := range res.Findings {
		ids = append(ids, f.RuleID)
	}
	require.Contains(t, ids, "both_engines_failed")
}

func TestPolicy_R9_FallbackDisabled(t *testing.T) {
	primary := &scriptedEngine{name: "tirith", result: mkWarn("tirith", "tirith_warning")}
	fallback := &scriptedEngine{name: "fallback", result: mkBlock("fallback", "rm_rf_root")}
	res, err := newPolicy(primary, fallback, false).CheckCommand(context.Background(), "x")
	require.NoError(t, err)
	require.Equal(t, VerdictWarn, res.Verdict)
	require.False(t, res.FallbackUsed)
}

func TestApplySafetyDecision_PrimaryAllowFallbackNil(t *testing.T) {
	primary := mkAllow()
	res := ApplySafetyDecision(primary, nil)
	require.Equal(t, VerdictAllow, res.Verdict)
}

func TestCreateSafetyEngine_FallbackOnly(t *testing.T) {
	cfg := config.SafetyConfig{Engine: "fallback", FallbackEnabled: true}
	engine := CreateSafetyEngine(cfg, SafetyRegistryOptions{})
	require.Equal(t, "fallback", engine.Name())
}

func TestCreateSafetyEngine_TirithWithFallback(t *testing.T) {
	cfg := config.SafetyConfig{Engine: "tirith", TirithPath: "auto", CheckTimeoutMs: 1000, FallbackEnabled: true}
	engine := CreateSafetyEngine(cfg, SafetyRegistryOptions{})
	require.Equal(t, "tirith-with-fallback", engine.Name())
}
