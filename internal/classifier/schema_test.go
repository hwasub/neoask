package classifier

import (
	"strings"
	"testing"
)

func TestValidateAssessment(t *testing.T) {
	t.Parallel()

	valid := `{
		"riskLevel":"medium",
		"userAuthorization":"high",
		"outcome":"allow",
		"rationale":"The command only reads file metadata."
	}`
	got, err := ValidateAssessment(valid)
	if err != nil {
		t.Fatalf("ValidateAssessment() error = %v", err)
	}
	if got.RiskLevel != RiskMedium || got.Authorization != AuthorizationHigh || got.Outcome != OutcomeAllow {
		t.Fatalf("ValidateAssessment() = %#v", got)
	}

	tests := map[string]string{
		"missing risk":        `{"userAuthorization":"high","outcome":"allow","rationale":"ok"}`,
		"invalid risk":        `{"riskLevel":"severe","userAuthorization":"high","outcome":"allow","rationale":"ok"}`,
		"invalid auth":        `{"riskLevel":"low","userAuthorization":"granted","outcome":"allow","rationale":"ok"}`,
		"invalid outcome":     `{"riskLevel":"low","userAuthorization":"high","outcome":"warn","rationale":"ok"}`,
		"empty rationale":     `{"riskLevel":"low","userAuthorization":"high","outcome":"allow","rationale":""}`,
		"oversized rationale": `{"riskLevel":"low","userAuthorization":"high","outcome":"allow","rationale":"` + strings.Repeat("x", 1001) + `"}`,
		"additional property": `{"riskLevel":"low","userAuthorization":"high","outcome":"allow","rationale":"ok","command":"rm -rf /"}`,
	}
	for name, input := range tests {
		name, input := name, input
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := ValidateAssessment(input); err == nil {
				t.Fatal("ValidateAssessment() error = nil")
			}
		})
	}
}

func TestAssessmentJSONSchemaReturnsCopy(t *testing.T) {
	t.Parallel()

	first := AssessmentJSONSchema()
	first[0] = 'x'
	second := AssessmentJSONSchema()
	if second[0] == 'x' {
		t.Fatal("AssessmentJSONSchema() returned shared mutable storage")
	}
}
