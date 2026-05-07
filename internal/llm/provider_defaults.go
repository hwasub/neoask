package llm

import (
	"github.com/hwasub/neoask/internal/config"
)

const DefaultLLMProvider = ProviderOpenAICompatible

// ProviderDefaultMetadata is the static defaults entry for a provider.
// `ModelEnv` and `BaseURL` are pointers so "unset" is distinguishable from
// "set to empty".
type ProviderDefaultMetadata struct {
	Model        string
	ModelEnv     *string
	APIKeyEnv    string
	BaseURL      *string
	TimeoutMs    int
	Capabilities ProviderCapabilities
	ModelChoices []string
}

// ProviderDefaults extends ProviderDefaultMetadata with the provider tag.
type ProviderDefaults struct {
	Provider Provider
	Model        string
	ModelEnv     *string
	APIKeyEnv    string
	BaseURL      *string
	TimeoutMs    int
	Capabilities ProviderCapabilities
	ModelChoices []string
}

// ProviderDefaultsTable is the canonical source of static provider defaults.
// Callers that need a mutation-safe copy must go through GetProviderDefaults
// or GetProviderCapabilities.
var ProviderDefaultsTable = map[Provider]ProviderDefaultMetadata{
	ProviderOpenAI: {
		Model:        "gpt-5.2",
		ModelEnv:     nil,
		APIKeyEnv:    "OPENAI_API_KEY",
		BaseURL:      nil,
		TimeoutMs:    30000,
		Capabilities: ProviderCapabilities{
			StructuredOutput: true,
			ToolUse:          true,
			JSONMode:         true,
			Streaming:        true,
		},
		ModelChoices: []string{"gpt-5.2", "gpt-5.2-mini"},
	},
	ProviderAnthropic: {
		Model:        "claude-opus-4-7",
		ModelEnv:     nil,
		APIKeyEnv:    "ANTHROPIC_API_KEY",
		BaseURL:      nil,
		TimeoutMs:    30000,
		Capabilities: ProviderCapabilities{
			StructuredOutput: false,
			ToolUse:          true,
			JSONMode:         false,
			Streaming:        true,
		},
		ModelChoices: []string{"claude-opus-4-7"},
	},
	ProviderOpenAICompatible: {
		Model:        "openrouter/auto",
		ModelEnv:     stringPtr("OPENROUTER_API_MODEL"),
		APIKeyEnv:    "OPENROUTER_API_KEY",
		BaseURL:      stringPtr("https://openrouter.ai/api/v1"),
		TimeoutMs:    30000,
		Capabilities: ProviderCapabilities{
			StructuredOutput: false,
			ToolUse:          false,
			JSONMode:         false,
			Streaming:        true,
		},
		ModelChoices: []string{},
	},
}

func stringPtr(s string) *string { v := s; return &v }

// GetProviderDefaults returns the defaults for a provider. If the provider's
// metadata has a non-nil ModelEnv and that env var is set to a non-empty
// value, that value overrides the static model default. All slice and map
// fields are deep-copied; mutating the result must not affect future calls.
//
// Unknown providers return a zero-value defaults struct; callers must
// validate the provider via the registry before consulting defaults.
func GetProviderDefaults(provider Provider, env Env) ProviderDefaults {
	meta, ok := ProviderDefaultsTable[provider]
	if !ok {
		return ProviderDefaults{Provider: provider}
	}
	model := meta.Model
	if meta.ModelEnv != nil && env != nil {
		if v, ok := env.Lookup(*meta.ModelEnv); ok && v != "" {
			model = v
		}
	}
	return ProviderDefaults{
		Provider:     provider,
		Model:        model,
		ModelEnv:     copyStringPtr(meta.ModelEnv),
		APIKeyEnv:    meta.APIKeyEnv,
		BaseURL:      copyStringPtr(meta.BaseURL),
		TimeoutMs:    meta.TimeoutMs,
		Capabilities: meta.Capabilities,
		ModelChoices: append([]string{}, meta.ModelChoices...),
	}
}

// GetProviderCapabilities returns a deep copy of the capabilities for a
// provider. Callers may mutate the returned value freely.
func GetProviderCapabilities(provider Provider) ProviderCapabilities {
	meta, ok := ProviderDefaultsTable[provider]
	if !ok {
		return ProviderCapabilities{}
	}
	return meta.Capabilities
}

func copyStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// ProviderFromConfig converts a config.LLMProvider into the package-local
// Provider type. The strings are equal so we just retag.
func ProviderFromConfig(p config.LLMProvider) Provider {
	return Provider(p)
}
