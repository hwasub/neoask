package llm_test

import (
	"testing"

	"github.com/sheeki03/neoask/internal/llm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// PD1: env override applied via ModelEnv lookup.
func TestProviderDefaultsPD1_ModelEnvOverride(t *testing.T) {
	env := llm.MapEnv{"OPENROUTER_API_MODEL": "anthropic/claude-3.5"}
	d := llm.GetProviderDefaults(llm.ProviderOpenAICompatible, env)
	assert.Equal(t, "anthropic/claude-3.5", d.Model)

	// Without env, the default model survives.
	d2 := llm.GetProviderDefaults(llm.ProviderOpenAICompatible, llm.MapEnv{})
	assert.Equal(t, "openrouter/auto", d2.Model)

	// Empty env value is not applied (mirrors TS behavior of `?? metadata.model`).
	envEmpty := llm.MapEnv{"OPENROUTER_API_MODEL": ""}
	d3 := llm.GetProviderDefaults(llm.ProviderOpenAICompatible, envEmpty)
	assert.Equal(t, "openrouter/auto", d3.Model)

	// Providers with ModelEnv=nil (openai, anthropic) ignore env.
	openaiEnv := llm.MapEnv{"OPENAI_MODEL": "should-not-override"}
	d4 := llm.GetProviderDefaults(llm.ProviderOpenAI, openaiEnv)
	assert.Equal(t, "gpt-5.2", d4.Model)
}

// PD2: capabilities are deep-copied — mutation of the returned struct must
// not affect future calls.
func TestProviderDefaultsPD2_DeepCopyCapabilities(t *testing.T) {
	d := llm.GetProviderDefaults(llm.ProviderOpenAI, llm.MapEnv{})
	d.Capabilities.StructuredOutput = false

	d2 := llm.GetProviderDefaults(llm.ProviderOpenAI, llm.MapEnv{})
	assert.True(t, d2.Capabilities.StructuredOutput, "second call must not see the mutation")

	// ModelChoices must also be a copy.
	d3 := llm.GetProviderDefaults(llm.ProviderOpenAI, llm.MapEnv{})
	d3.ModelChoices = append(d3.ModelChoices, "junk-model")
	d4 := llm.GetProviderDefaults(llm.ProviderOpenAI, llm.MapEnv{})
	assert.NotContains(t, d4.ModelChoices, "junk-model")
}

// GetProviderCapabilities returns the right baseline.
func TestProviderCapabilities_Baseline(t *testing.T) {
	caps := llm.GetProviderCapabilities(llm.ProviderAnthropic)
	assert.False(t, caps.StructuredOutput)
	assert.True(t, caps.ToolUse)
	assert.False(t, caps.JSONMode)
	assert.True(t, caps.Streaming)
}

// Sanity: PROVIDER_DEFAULTS table has the canonical models.
func TestProviderDefaultsTable_CanonicalModels(t *testing.T) {
	require.Equal(t, "gpt-5.2", llm.ProviderDefaultsTable[llm.ProviderOpenAI].Model)
	require.Equal(t, "claude-opus-4-7", llm.ProviderDefaultsTable[llm.ProviderAnthropic].Model)
	require.Equal(t, "openrouter/auto", llm.ProviderDefaultsTable[llm.ProviderOpenAICompatible].Model)
}
