package llm

import (
	"github.com/hwasub/neoask/internal/config"
)

// GetProviderDefaults returns config's defaults for a provider. A non-empty
// value in the provider's model environment variable replaces the model.
func GetProviderDefaults(provider Provider, env Env) config.ModelConfig {
	model := config.DefaultModel(config.LLMProvider(provider))
	name := config.ProviderDefaultsFor(model.Provider).ModelEnv
	if name != "" && env != nil {
		if value, ok := env.Lookup(name); ok && value != "" {
			model.Model = value
		}
	}
	return model
}

// ProviderFromConfig converts a config.LLMProvider into the package-local
// Provider type. The strings are equal so we just retag.
func ProviderFromConfig(p config.LLMProvider) Provider {
	return Provider(p)
}
