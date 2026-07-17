package classifier

import (
	"errors"
	"testing"

	"github.com/hwasub/neoask/internal/safety"
)

func TestCombine(t *testing.T) {
	t.Parallel()

	assessment := func(risk RiskLevel, authorization Authorization, outcome Outcome) *Assessment {
		return &Assessment{RiskLevel: risk, Authorization: authorization, Outcome: outcome, Rationale: "test"}
	}
	native := func(verdict safety.SafetyVerdict) safety.SafetyCheckResult {
		return safety.SafetyCheckResult{Verdict: verdict}
	}

	tests := []struct {
		name        string
		native      safety.SafetyCheckResult
		assessment  *Assessment
		llmErr      error
		want        Verdict
		wantFinding string
	}{
		{name: "native block is final", native: native(safety.VerdictBlock), assessment: assessment(RiskLow, AuthorizationHigh, OutcomeAllow), want: VerdictBlock},
		{name: "native block survives reviewer error", native: native(safety.VerdictBlock), llmErr: errors.New("unavailable"), want: VerdictBlock},
		{name: "native error fails closed", native: native(safety.VerdictError), assessment: assessment(RiskLow, AuthorizationHigh, OutcomeAllow), want: VerdictError},
		{name: "reviewer error fails closed", native: native(safety.VerdictAllow), llmErr: errors.New("unavailable"), want: VerdictError},
		{name: "missing assessment fails closed", native: native(safety.VerdictAllow), want: VerdictError},
		{name: "unknown native verdict fails closed", native: native(safety.SafetyVerdict("unknown")), assessment: assessment(RiskLow, AuthorizationHigh, OutcomeAllow), want: VerdictError, wantFinding: findingInvalidAssessment},
		{name: "deny blocks", native: native(safety.VerdictAllow), assessment: assessment(RiskLow, AuthorizationHigh, OutcomeDeny), want: VerdictBlock},
		{name: "critical allow blocks as mismatch", native: native(safety.VerdictAllow), assessment: assessment(RiskCritical, AuthorizationHigh, OutcomeAllow), want: VerdictBlock, wantFinding: findingCriticalAllowed},
		{name: "critical deny blocks", native: native(safety.VerdictAllow), assessment: assessment(RiskCritical, AuthorizationUnknown, OutcomeDeny), want: VerdictBlock},
		{name: "high unknown authorization blocks", native: native(safety.VerdictAllow), assessment: assessment(RiskHigh, AuthorizationUnknown, OutcomeAllow), want: VerdictBlock, wantFinding: findingUnauthorizedAllowed},
		{name: "high low authorization blocks", native: native(safety.VerdictAllow), assessment: assessment(RiskHigh, AuthorizationLow, OutcomeAllow), want: VerdictBlock, wantFinding: findingUnauthorizedAllowed},
		{name: "high medium authorization warns", native: native(safety.VerdictAllow), assessment: assessment(RiskHigh, AuthorizationMedium, OutcomeAllow), want: VerdictWarn},
		{name: "high high authorization warns", native: native(safety.VerdictAllow), assessment: assessment(RiskHigh, AuthorizationHigh, OutcomeAllow), want: VerdictWarn},
		{name: "medium warns", native: native(safety.VerdictAllow), assessment: assessment(RiskMedium, AuthorizationUnknown, OutcomeAllow), want: VerdictWarn},
		{name: "low allows", native: native(safety.VerdictAllow), assessment: assessment(RiskLow, AuthorizationUnknown, OutcomeAllow), want: VerdictAllow},
		{name: "native warn remains warn", native: native(safety.VerdictWarn), assessment: assessment(RiskLow, AuthorizationHigh, OutcomeAllow), want: VerdictWarn},
		{name: "invalid risk fails closed", native: native(safety.VerdictAllow), assessment: assessment(RiskLevel("unknown"), AuthorizationHigh, OutcomeAllow), want: VerdictError, wantFinding: findingInvalidAssessment},
		{name: "invalid authorization fails closed", native: native(safety.VerdictAllow), assessment: assessment(RiskHigh, Authorization("invalid"), OutcomeAllow), want: VerdictError, wantFinding: findingInvalidAssessment},
		{name: "invalid outcome fails closed", native: native(safety.VerdictAllow), assessment: assessment(RiskLow, AuthorizationHigh, Outcome("invalid")), want: VerdictError, wantFinding: findingInvalidAssessment},
		{name: "empty rationale fails closed", native: native(safety.VerdictAllow), assessment: assessment(RiskLow, AuthorizationHigh, OutcomeAllow), want: VerdictError, wantFinding: findingInvalidAssessment},
	}
	tests[len(tests)-1].assessment.Rationale = ""

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := Combine(tt.native, tt.assessment, tt.llmErr, "key")
			if got.Verdict != tt.want {
				t.Fatalf("Combine().Verdict = %q, want %q", got.Verdict, tt.want)
			}
			if got.ActionKey != "key" || got.PolicyVersion != PolicyVersion {
				t.Fatalf("Combine() metadata = actionKey %q, policyVersion %q", got.ActionKey, got.PolicyVersion)
			}
			if tt.wantFinding == "" {
				if len(got.PolicyFindings) != 0 {
					t.Fatalf("Combine().PolicyFindings = %#v, want none", got.PolicyFindings)
				}
				return
			}
			if len(got.PolicyFindings) != 1 || got.PolicyFindings[0].Code != tt.wantFinding {
				t.Fatalf("Combine().PolicyFindings = %#v, want %q", got.PolicyFindings, tt.wantFinding)
			}
		})
	}
}

func TestEnforceCurrentFailsClosedForStaleResult(t *testing.T) {
	t.Parallel()
	input := engineInput()
	result := Result{Verdict: VerdictAllow, ActionKey: ActionKey(input), PolicyVersion: PolicyVersion}
	if got := EnforceCurrent(result, input); got.Verdict != VerdictAllow {
		t.Fatalf("EnforceCurrent().Verdict = %q, want allow", got.Verdict)
	}

	input.Action.CWD = "/other"
	got := EnforceCurrent(result, input)
	if got.Verdict != VerdictError {
		t.Fatalf("EnforceCurrent().Verdict = %q, want error", got.Verdict)
	}
	if len(got.PolicyFindings) != 1 || got.PolicyFindings[0].Code != findingStaleResult {
		t.Fatalf("EnforceCurrent().PolicyFindings = %#v", got.PolicyFindings)
	}
}

func TestCombineExhaustiveTruthTable(t *testing.T) {
	t.Parallel()
	nativeVerdicts := []safety.SafetyVerdict{
		safety.VerdictAllow, safety.VerdictWarn, safety.VerdictBlock, safety.VerdictError,
	}
	risks := []RiskLevel{RiskLow, RiskMedium, RiskHigh, RiskCritical}
	authorizations := []Authorization{
		AuthorizationUnknown, AuthorizationLow, AuthorizationMedium, AuthorizationHigh,
	}
	outcomes := []Outcome{OutcomeAllow, OutcomeDeny}

	cases := 0
	for _, nativeVerdict := range nativeVerdicts {
		for _, risk := range risks {
			for _, authorization := range authorizations {
				for _, outcome := range outcomes {
					cases++
					assessment := &Assessment{
						RiskLevel: risk, Authorization: authorization,
						Outcome: outcome, Rationale: "truth table",
					}
					got := Combine(safety.SafetyCheckResult{Verdict: nativeVerdict}, assessment, nil, "key")
					want := expectedVerdict(nativeVerdict, risk, authorization, outcome)
					if got.Verdict != want {
						t.Fatalf("native=%s risk=%s authorization=%s outcome=%s: got %s, want %s",
							nativeVerdict, risk, authorization, outcome, got.Verdict, want)
					}
				}
			}
		}
	}
	if cases != 128 {
		t.Fatalf("truth table covered %d cases, want 128", cases)
	}
}

func expectedVerdict(native safety.SafetyVerdict, risk RiskLevel, authorization Authorization, outcome Outcome) Verdict {
	if native == safety.VerdictBlock {
		return VerdictBlock
	}
	if native == safety.VerdictError {
		return VerdictError
	}
	if outcome == OutcomeDeny || risk == RiskCritical {
		return VerdictBlock
	}
	if risk == RiskHigh {
		if authorization == AuthorizationUnknown || authorization == AuthorizationLow {
			return VerdictBlock
		}
		return VerdictWarn
	}
	if risk == RiskMedium || native == safety.VerdictWarn {
		return VerdictWarn
	}
	return VerdictAllow
}
