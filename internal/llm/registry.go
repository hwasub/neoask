package llm

import (
	"net/http"

	"github.com/hwasub/neoask/internal/config"
)

// RegistryOptions bundles per-provider construction knobs that the registry
// passes through to the corresponding adapter.
//
// All adapters accept an Env (defaults to OSEnv at the cmd/* layer) and an
// optional DebugLogger. Anthropic and OpenAI adapters allow a custom HTTP
// client (used to inject the SDK's retry/middleware in tests). The
// OpenAI-compatible adapter takes its own *http.Client because it hand-rolls
// the SSE parser.
type RegistryOptions struct {
	Env             Env
	Debug           DebugLogger
	HTTPClient      *http.Client
	OpenAIBaseURL   string
}

// BackendBuilder produces an LLMBackend for a given provider. The registry
// uses a builder map so test code can stub a provider in (e.g., a fake) by
// replacing the entry before calling CreateLLMBackend.
type BackendBuilder func(cfg config.ModelConfig, opts RegistryOptions) (LLMBackend, error)

// builders is the active provider map. cmd/main.go wires the real adapter
// constructors via Register; tests can override entries directly.
var builders = map[Provider]BackendBuilder{}

// Register associates a provider with a builder. Subsequent calls overwrite
// any previous registration.
func Register(provider Provider, builder BackendBuilder) {
	builders[provider] = builder
}

// CreateLLMBackend resolves cfg.Provider to a registered adapter and returns
// the constructed backend. Unknown providers yield a typed ConfigError.
func CreateLLMBackend(cfg config.ModelConfig, opts RegistryOptions) (LLMBackend, error) {
	provider := ProviderFromConfig(cfg.Provider)
	builder, ok := builders[provider]
	if !ok {
		return nil, NewConfigError("llm.error.unknown_provider", string(cfg.Provider))
	}
	return builder(cfg, opts)
}

// HasBuilder reports whether a builder is registered for the given provider.
// Used by tests to assert wiring without invoking it.
func HasBuilder(provider Provider) bool {
	_, ok := builders[provider]
	return ok
}
