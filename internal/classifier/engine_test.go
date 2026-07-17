package classifier

import (
	"context"
	"errors"
	"testing"

	"github.com/hwasub/neoask/internal/safety"
)

type stubNative struct {
	result safety.SafetyCheckResult
	err    error
	calls  int
	input  string
}

func (s *stubNative) Name() string { return "stub-native" }
func (s *stubNative) IsAvailable(context.Context) (bool, error) {
	return true, nil
}
func (s *stubNative) CheckCommand(_ context.Context, command string) (safety.SafetyCheckResult, error) {
	s.calls++
	s.input = command
	return s.result, s.err
}

type stubReviewer struct {
	assessment Assessment
	err        error
	calls      int
	input      ReviewInput
}

func (s *stubReviewer) ReviewCommand(_ context.Context, input ReviewInput) (Assessment, error) {
	s.calls++
	s.input = input
	return s.assessment, s.err
}

func engineInput() ReviewInput {
	return ReviewInput{
		UserEvidence: []UserEvidence{{Source: EvidencePrompt, Content: "find large files here"}},
		Action: Action{
			Command:       "find . -size +100M",
			ExecutionMode: "argv",
			Program:       "find",
			Args:          []string{".", "-size", "+100M"},
			CWD:           "/tmp/work",
			OS:            "darwin",
			Shell:         "zsh",
		},
	}
}

func lowAssessment() Assessment {
	return Assessment{
		RiskLevel: RiskLow, Authorization: AuthorizationMedium,
		Outcome: OutcomeAllow, Rationale: "read only",
	}
}

func TestEngineRunsBothClassifiers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		native     safety.SafetyCheckResult
		nativeErr  error
		assessment Assessment
		llmErr     error
		want       Verdict
	}{
		{name: "both allow", native: safety.SafetyCheckResult{Verdict: safety.VerdictAllow}, assessment: lowAssessment(), want: VerdictAllow},
		{name: "native block", native: safety.SafetyCheckResult{Verdict: safety.VerdictBlock}, assessment: lowAssessment(), want: VerdictBlock},
		{name: "native error", nativeErr: errors.New("native unavailable"), assessment: lowAssessment(), want: VerdictError},
		{name: "reviewer error", native: safety.SafetyCheckResult{Verdict: safety.VerdictAllow}, llmErr: errors.New("reviewer unavailable"), want: VerdictError},
		{name: "reviewer deny", native: safety.SafetyCheckResult{Verdict: safety.VerdictAllow}, assessment: Assessment{RiskLevel: RiskHigh, Authorization: AuthorizationUnknown, Outcome: OutcomeDeny, Rationale: "not authorized"}, want: VerdictBlock},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			native := &stubNative{result: tt.native, err: tt.nativeErr}
			reviewer := &stubReviewer{assessment: tt.assessment, err: tt.llmErr}
			input := engineInput()
			got := NewEngine(native, reviewer).ClassifyCommand(context.Background(), input)

			if native.calls != 1 || reviewer.calls != 1 {
				t.Fatalf("calls = native %d, reviewer %d; want 1 each", native.calls, reviewer.calls)
			}
			if native.input != input.Action.Command || reviewer.input.Action.Command != input.Action.Command {
				t.Fatalf("classifiers did not receive the exact command")
			}
			if got.Verdict != tt.want {
				t.Fatalf("ClassifyCommand().Verdict = %q, want %q", got.Verdict, tt.want)
			}
			if got.ActionKey != ActionKey(input) {
				t.Fatalf("ClassifyCommand().ActionKey = %q, want %q", got.ActionKey, ActionKey(input))
			}
			if tt.nativeErr != nil && got.NativeError == "" {
				t.Fatal("ClassifyCommand().NativeError is empty")
			}
			if tt.llmErr != nil && got.LLMError == "" {
				t.Fatal("ClassifyCommand().LLMError is empty")
			}
		})
	}
}
