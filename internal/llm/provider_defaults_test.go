package llm_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/hwasub/neoask/internal/config"
	"github.com/hwasub/neoask/internal/llm"
)

func TestProviderDefaultsModelEnvOverride(t *testing.T) {
	for _, tc := range []struct {
		name     string
		provider llm.Provider
		env      llm.MapEnv
		want     string
	}{
		{"set", llm.ProviderOpenAICompatible, llm.MapEnv{"OPENROUTER_API_MODEL": "vendor/model"}, "vendor/model"},
		{"unset", llm.ProviderOpenAICompatible, llm.MapEnv{}, "openrouter/auto"},
		{"empty", llm.ProviderOpenAICompatible, llm.MapEnv{"OPENROUTER_API_MODEL": ""}, "openrouter/auto"},
		{"other provider", llm.ProviderOpenAI, llm.MapEnv{"OPENROUTER_API_MODEL": "vendor/model"}, "gpt-5.2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, llm.GetProviderDefaults(tc.provider, tc.env).Model)
		})
	}
}

func TestProviderDefaultsMatchConfig(t *testing.T) {
	for _, provider := range []config.LLMProvider{
		config.ProviderOpenAI, config.ProviderAnthropic, config.ProviderOpenAICompatible,
	} {
		assert.Equal(t, config.DefaultModel(provider), llm.GetProviderDefaults(llm.ProviderFromConfig(provider), nil))
	}
}
