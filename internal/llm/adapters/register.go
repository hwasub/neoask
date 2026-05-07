package adapters

import (
	"github.com/sheeki03/neoask/internal/config"
	"github.com/sheeki03/neoask/internal/llm"
)

// Register installs all built-in adapters into the llm package's registry.
//
// cmd/main.go calls this once at startup. Tests that want to swap an adapter
// can call llm.Register(provider, ...) afterwards.
func Register() {
	llm.Register(llm.ProviderOpenAI, func(cfg config.ModelConfig, opts llm.RegistryOptions) (llm.LLMBackend, error) {
		return NewOpenAIAdapter(cfg, OpenAIOptions{
			Env:    opts.Env,
			Debug:  opts.Debug,
			Client: opts.HTTPClient,
		})
	})
	llm.Register(llm.ProviderAnthropic, func(cfg config.ModelConfig, opts llm.RegistryOptions) (llm.LLMBackend, error) {
		return NewAnthropicAdapter(cfg, AnthropicOptions{
			Env:    opts.Env,
			Debug:  opts.Debug,
			Client: opts.HTTPClient,
		})
	})
	llm.Register(llm.ProviderOpenAICompatible, func(cfg config.ModelConfig, opts llm.RegistryOptions) (llm.LLMBackend, error) {
		return NewOpenAICompatibleAdapter(cfg, OpenAICompatibleOptions{
			Env:    opts.Env,
			Debug:  opts.Debug,
			Client: opts.HTTPClient,
		})
	})
}

// init triggers Register on package import — convenient for the main binary
// since cmd/neoask just needs to import this package once. Tests that want to
// re-register an adapter still can.
func init() { Register() }
