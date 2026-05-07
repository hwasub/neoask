package redact

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTextRedactsApiKeyShape(t *testing.T) {
	got := Text("token sk-abcdef1234567890 here")
	assert.NotContains(t, got, "sk-abcdef1234567890")
	assert.Contains(t, got, "[REDACTED]")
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
