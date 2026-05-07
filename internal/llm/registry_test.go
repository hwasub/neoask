package llm_test

import (
	"context"
	"testing"

	"github.com/sheeki03/neoask/internal/config"
	apperrors "github.com/sheeki03/neoask/internal/errors"
	"github.com/sheeki03/neoask/internal/llm"
	// Importing the adapters package registers the three built-in providers
	// via its init().
	_ "github.com/sheeki03/neoask/internal/llm/adapters"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func sptr(s string) *string { return &s }

// RG1: provider=openai → OpenAIAdapter.
func TestRegistryRG1_OpenAI(t *testing.T) {
	cfg := config.ModelConfig{
		Provider:  config.ProviderOpenAI,
		Model:     "gpt-5.2",
		APIKeyEnv: sptr("OPENAI_API_KEY"),
		TimeoutMs: 30000,
		Capabilities: config.ProviderCapabilities{StructuredOutput: true, ToolUse: true, Streaming: true},
	}
	backend, err := llm.CreateLLMBackend(cfg, llm.RegistryOptions{
		Env: llm.MapEnv{"OPENAI_API_KEY": "sk-test123456789012"},
	})
	require.NoError(t, err)
	assert.Equal(t, llm.ProviderOpenAI, backend.Provider())
	assert.Equal(t, "gpt-5.2", backend.Model())
}

// RG2: provider=openai-compatible → OpenAICompatibleAdapter.
func TestRegistryRG2_OpenAICompatible(t *testing.T) {
	cfg := config.ModelConfig{
		Provider:  config.ProviderOpenAICompatible,
		Model:     "openrouter/auto",
		APIKeyEnv: sptr("OPENROUTER_API_KEY"),
		BaseURL:   sptr("https://openrouter.ai/api/v1"),
		TimeoutMs: 30000,
		Capabilities: config.ProviderCapabilities{Streaming: true},
	}
	backend, err := llm.CreateLLMBackend(cfg, llm.RegistryOptions{
		Env: llm.MapEnv{"OPENROUTER_API_KEY": "or-test123456789012"},
	})
	require.NoError(t, err)
	assert.Equal(t, llm.ProviderOpenAICompatible, backend.Provider())
}

// RG3: provider=anthropic → AnthropicAdapter.
func TestRegistryRG3_Anthropic(t *testing.T) {
	cfg := config.ModelConfig{
		Provider:  config.ProviderAnthropic,
		Model:     "claude-opus-4-7",
		APIKeyEnv: sptr("ANTHROPIC_API_KEY"),
		TimeoutMs: 30000,
		Capabilities: config.ProviderCapabilities{ToolUse: true, Streaming: true},
	}
	backend, err := llm.CreateLLMBackend(cfg, llm.RegistryOptions{
		Env: llm.MapEnv{"ANTHROPIC_API_KEY": "sk-ant-test123456789"},
	})
	require.NoError(t, err)
	assert.Equal(t, llm.ProviderAnthropic, backend.Provider())
}

// RG4: unknown provider → typed ConfigError.
func TestRegistryRG4_UnknownProvider(t *testing.T) {
	cfg := config.ModelConfig{
		Provider: config.LLMProvider("bogus"),
		Model:    "x",
	}
	_, err := llm.CreateLLMBackend(cfg, llm.RegistryOptions{})
	require.Error(t, err)
	var typed *apperrors.Error
	require.ErrorAs(t, err, &typed)
	assert.Equal(t, apperrors.KindConfig, typed.Kind())
}

// Missing API key surfaces a typed ConfigError, not a panic.
func TestRegistry_MissingAPIKey(t *testing.T) {
	cfg := config.ModelConfig{
		Provider:  config.ProviderOpenAI,
		Model:     "gpt-5.2",
		APIKeyEnv: sptr("OPENAI_API_KEY"),
		TimeoutMs: 30000,
		Capabilities: config.ProviderCapabilities{StructuredOutput: true},
	}
	_, err := llm.CreateLLMBackend(cfg, llm.RegistryOptions{
		Env: llm.MapEnv{},
	})
	require.Error(t, err)
	var typed *apperrors.Error
	require.ErrorAs(t, err, &typed)
	assert.Equal(t, apperrors.KindConfig, typed.Kind())
}

// HasBuilder reflects the wired providers after init.
func TestRegistry_HasBuilder(t *testing.T) {
	assert.True(t, llm.HasBuilder(llm.ProviderOpenAI))
	assert.True(t, llm.HasBuilder(llm.ProviderAnthropic))
	assert.True(t, llm.HasBuilder(llm.ProviderOpenAICompatible))
	assert.False(t, llm.HasBuilder("bogus"))
}

// Smoke: ListModels returns nil/empty for adapters that don't enumerate.
func TestRegistry_ListModelsEmpty(t *testing.T) {
	cfg := config.ModelConfig{
		Provider:  config.ProviderAnthropic,
		Model:     "claude-opus-4-7",
		APIKeyEnv: sptr("ANTHROPIC_API_KEY"),
		TimeoutMs: 30000,
	}
	backend, err := llm.CreateLLMBackend(cfg, llm.RegistryOptions{
		Env: llm.MapEnv{"ANTHROPIC_API_KEY": "sk-ant-test123456789"},
	})
	require.NoError(t, err)
	models, err := backend.ListModels(context.Background())
	assert.NoError(t, err)
	assert.Empty(t, models)
}
