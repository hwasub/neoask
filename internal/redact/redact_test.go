package redact

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTextRedactsApiKeyShape(t *testing.T) {
	got := Text("token sk-abcdef1234567890 here")
	assert.NotContains(t, got, "sk-abcdef1234567890")
	assert.Contains(t, got, "[REDACTED_SECRET:")
}

func TestTextRedactsAnthropicShape(t *testing.T) {
	got := Text("auth sk-ant-aaaaaaaaaaaa more")
	assert.NotContains(t, got, "sk-ant-aaaaaaaaaaaa")
}

func TestTextRedactsBearerHeader(t *testing.T) {
	got := Text("Authorization: Bearer abcdefghijklmnop12")
	assert.NotContains(t, got, "abcdefghijklmnop12")
}

func TestTextRedactsAssignmentForms(t *testing.T) {
	got := Text("OPENAI_API_KEY=very-secret-xyz12345")
	assert.True(t, strings.HasPrefix(got, "OPENAI_API_KEY="))
	assert.NotContains(t, got, "very-secret-xyz12345")
}

func TestTextRedactsEnvValuesByName(t *testing.T) {
	env := MapEnv{"OPENAI_API_KEY": "topsecret-value-xyz"}
	got := TextWithEnv("the value is topsecret-value-xyz here", env)
	assert.NotContains(t, got, "topsecret-value-xyz")
}

func TestTextSkipsShortEnvValues(t *testing.T) {
	env := MapEnv{"OPENAI_API_KEY": "short"}
	got := TextWithEnv("the value is short here", env)
	assert.Contains(t, got, "short")
}

func TestTextSkipsNonSensitiveEnvKeys(t *testing.T) {
	env := MapEnv{"PATH": "/usr/local/bin:/usr/bin"}
	got := TextWithEnv("PATH=/usr/local/bin:/usr/bin", env)
	assert.Contains(t, got, "/usr/local/bin")
}

func TestTruncateUTF8ShortInputUnchanged(t *testing.T) {
	got := TruncateUTF8("hello", 100)
	assert.Equal(t, "hello", got)
}

func TestTruncateUTF8AsciiBoundary(t *testing.T) {
	got := TruncateUTF8("abcdefgh", 5)
	assert.Equal(t, "abcde", got)
}

func TestTruncateUTF8MultibyteBoundary(t *testing.T) {
	in := "안녕하세요"
	got := TruncateUTF8(in, 4)
	assert.True(t, len(got) <= 4)
	for _, r := range got {
		assert.NotEqual(t, '�', r)
	}
}

func TestUnknownRedactsNested(t *testing.T) {
	in := map[string]any{
		"prompt": "use sk-abcdefghijklmnop please",
		"meta": []any{
			"sk-ant-1234567890aa",
		},
	}
	out := Unknown(in).(map[string]any)
	assert.NotContains(t, out["prompt"].(string), "sk-abcdefghijklmnop")
	arr := out["meta"].([]any)
	assert.NotContains(t, arr[0].(string), "sk-ant-1234567890aa")
}

func TestScanDetectsHighEntropyCandidate(t *testing.T) {
	secret := "wJalrXUtnFEMI-K7MDENG-bPxRfiCYEXAMPLEKEY"
	got := ScanWithEnv("value="+secret, MapEnv{})

	if assert.Len(t, got.Findings, 1) {
		finding := got.Findings[0]
		assert.Equal(t, FindingHighEntropy, finding.Kind)
		assert.Equal(t, "medium", finding.Confidence)
		assert.Equal(t, len(secret), finding.Length)
		assert.Regexp(t, `^fp_[0-9a-f]{8}$`, finding.Fingerprint)
		assert.NotContains(t, finding.Masked, secret)
	}
	assert.NotContains(t, got.Redacted, secret)
	assert.Contains(t, got.Redacted, "[REDACTED_SECRET:fp_")
}

func TestScanExemptsCommonIdentifiers(t *testing.T) {
	values := []string{
		"550e8400-e29b-41d4-a716-446655440000",
		"0123456789abcdef0123456789abcdef01234567",
		"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	}
	for _, value := range values {
		got := ScanWithEnv(value, MapEnv{})
		assert.Empty(t, got.Findings, value)
		assert.Equal(t, value, got.Redacted)
	}
}

func TestScanEnvironmentValueHasNoRawFindingField(t *testing.T) {
	secret := "environment-secret-material-123"
	got := ScanWithEnv("before "+secret+" after", MapEnv{"SERVICE_TOKEN": secret})

	if assert.Len(t, got.Findings, 1) {
		assert.Equal(t, FindingEnvironment, got.Findings[0].Kind)
	}
	encoded, err := json.Marshal(got.Findings)
	assert.NoError(t, err)
	assert.NotContains(t, string(encoded), secret)
	assert.NotContains(t, got.Redacted, secret)
}

func TestKnownPatternWinsOverEntropy(t *testing.T) {
	secret := "sk-abcdefghijklmnopqrstuvwxyz012345"
	got := ScanWithEnv(secret, MapEnv{})

	if assert.Len(t, got.Findings, 1) {
		assert.Equal(t, FindingKnownPattern, got.Findings[0].Kind)
	}
}

func TestTextWithApprovedRevealsOnlySelectedFinding(t *testing.T) {
	first := "sk-first-secret-value-1234567890"
	second := "sk-second-secret-value-0987654321"
	input := first + " " + second
	findings := ScanWithEnv(input, MapEnv{}).Findings
	if !assert.Len(t, findings, 2) {
		return
	}

	output := TextWithEnvAndApproved(input, MapEnv{}, []string{findings[1].Fingerprint})
	assert.NotContains(t, output, first)
	assert.Contains(t, output, second)
	assert.Contains(t, output, findings[0].Fingerprint)
}
