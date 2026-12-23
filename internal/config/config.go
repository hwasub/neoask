package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/paths"
)

type LLMProvider string

const (
	ProviderOpenAI           LLMProvider = "openai"
	ProviderAnthropic        LLMProvider = "anthropic"
	ProviderOpenAICompatible LLMProvider = "openai-compatible"

	DefaultProvider LLMProvider = ProviderOpenAICompatible
)

type ProviderCapabilities struct {
	StructuredOutput bool `json:"structuredOutput"`
	ToolUse          bool `json:"toolUse"`
	JSONMode         bool `json:"jsonMode"`
	Streaming        bool `json:"streaming"`
}

type ModelConfig struct {
	Provider     LLMProvider          `json:"provider"`
	Model        string               `json:"model"`
	APIKeyEnv    *string              `json:"apiKeyEnv"`
	APIKey       *string              `json:"apiKey"`
	BaseURL      *string              `json:"baseUrl"`
	TimeoutMs    int                  `json:"timeoutMs"`
	Capabilities ProviderCapabilities `json:"capabilities"`
}

type SafetyConfig struct {
}

type ClassifierConfig struct {
	Model     string `json:"model,omitempty"`
	TimeoutMs int    `json:"timeoutMs,omitempty"`
}

type ContextConfig struct {
	Enabled               bool `json:"enabled"`
	IncludeGit            bool `json:"includeGit"`
	IncludePackageScripts bool `json:"includePackageScripts"`
}

type StdinConfig struct {
	Enabled             bool `json:"enabled"`
	MaxBytes            int  `json:"maxBytes"`
	HistoryPreviewBytes int  `json:"historyPreviewBytes"`
}

type HistoryConfig struct {
	Enabled               bool   `json:"enabled"`
	Path                  string `json:"path"`
	MaxStdoutPreviewBytes int    `json:"maxStdoutPreviewBytes"`
	MaxStderrPreviewBytes int    `json:"maxStderrPreviewBytes"`
	MaxBytes              int    `json:"maxBytes"`
}

const (
	minHistoryBytes = 64 << 10
	maxHistoryBytes = 1 << 30
)

type UIConfig struct {
	Mode     string `json:"mode"`
	Color    string `json:"color"`
	Language string `json:"language"`
	Mouse    string `json:"mouse"`
}

type Config struct {
	LLM        ModelConfig      `json:"llm"`
	Classifier ClassifierConfig `json:"classifier"`
	Safety     SafetyConfig     `json:"safety"`
	Context    ContextConfig    `json:"context"`
	Stdin      StdinConfig      `json:"stdin"`
	History    HistoryConfig    `json:"history"`
	UI         UIConfig         `json:"ui"`
}

type rawConfig struct {
	LLM        *json.RawMessage `json:"llm,omitempty"`
	Classifier *json.RawMessage `json:"classifier,omitempty"`
	Safety     *json.RawMessage `json:"safety,omitempty"`
	Context    *json.RawMessage `json:"context,omitempty"`
	Stdin      *json.RawMessage `json:"stdin,omitempty"`
	History    *json.RawMessage `json:"history,omitempty"`
	UI         *json.RawMessage `json:"ui,omitempty"`
	// Reject unknown top-level keys via DisallowUnknownFields.
}

type rawModelConfig struct {
	Provider     *LLMProvider          `json:"provider,omitempty"`
	Model        *string               `json:"model,omitempty"`
	APIKeyEnv    *string               `json:"apiKeyEnv,omitempty"`
	APIKey       *string               `json:"apiKey,omitempty"`
	BaseURL      *string               `json:"baseUrl,omitempty"`
	TimeoutMs    *int                  `json:"timeoutMs,omitempty"`
	Capabilities *ProviderCapabilities `json:"capabilities,omitempty"`
}

func Default() Config {
	return Config{
		LLM:        DefaultModel(DefaultProvider),
		Classifier: ClassifierConfig{},
		Safety:     defaultSafety(),
		Context:    defaultContext(),
		Stdin:      defaultStdin(),
		History:    defaultHistory(),
		UI:         defaultUI(),
	}
}

func DefaultModel(p LLMProvider) ModelConfig {
	d := ProviderDefaultsFor(p)
	return ModelConfig{
		Provider:     p,
		Model:        d.Model,
		APIKeyEnv:    strPtr(d.APIKeyEnv),
		APIKey:       nil,
		BaseURL:      strPtr(d.BaseURL),
		TimeoutMs:    d.TimeoutMs,
		Capabilities: d.Capabilities,
	}
}

func defaultSafety() SafetyConfig {
	return SafetyConfig{}
}

func defaultContext() ContextConfig {
	return ContextConfig{
		Enabled:               true,
		IncludeGit:            true,
		IncludePackageScripts: true,
	}
}

func defaultStdin() StdinConfig {
	return StdinConfig{
		Enabled:             true,
		MaxBytes:            65536,
		HistoryPreviewBytes: 4096,
	}
}

func defaultHistory() HistoryConfig {
	return HistoryConfig{
		Enabled:               true,
		Path:                  paths.Default().HistoryFile,
		MaxStdoutPreviewBytes: 8192,
		MaxStderrPreviewBytes: 8192,
		MaxBytes:              10 << 20,
	}
}

func defaultUI() UIConfig {
	return UIConfig{
		Mode:     "auto",
		Color:    "auto",
		Language: "auto",
		Mouse:    "auto",
	}
}

type ProviderDefaults struct {
	Model string
	// ModelEnv names an environment variable that overrides Model during setup.
	ModelEnv     string
	APIKeyEnv    string
	BaseURL      string
	TimeoutMs    int
	Capabilities ProviderCapabilities
}

// ProviderDefaultsFor is the only table of per-provider defaults. An unknown
// provider gets the default provider's values; validate rejects its name.
func ProviderDefaultsFor(p LLMProvider) ProviderDefaults {
	switch p {
	case ProviderOpenAI:
		return ProviderDefaults{
			Model:     "gpt-5.2",
			APIKeyEnv: "OPENAI_API_KEY",
			TimeoutMs: 30000,
			Capabilities: ProviderCapabilities{
				StructuredOutput: true,
				ToolUse:          true,
				JSONMode:         true,
				Streaming:        true,
			},
		}
	case ProviderAnthropic:
		return ProviderDefaults{
			Model:     "claude-opus-4-7",
			APIKeyEnv: "ANTHROPIC_API_KEY",
			TimeoutMs: 30000,
			Capabilities: ProviderCapabilities{
				ToolUse:   true,
				Streaming: true,
			},
		}
	default:
		return ProviderDefaults{
			Model:        "openrouter/auto",
			ModelEnv:     "OPENROUTER_API_MODEL",
			APIKeyEnv:    "OPENROUTER_API_KEY",
			BaseURL:      "https://openrouter.ai/api/v1",
			TimeoutMs:    30000,
			Capabilities: ProviderCapabilities{Streaming: true},
		}
	}
}

func Load(configPath string) (Config, error) {
	if configPath == "" {
		configPath = paths.Default().ConfigFile
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Default(), nil
		}
		return Config{}, apperrors.Config("error.config.read_failed", configPath).WithCause(err)
	}
	cfg, err := parse(data)
	if err != nil {
		var syntaxErr *json.SyntaxError
		if errors.As(err, &syntaxErr) {
			return Config{}, apperrors.Config("error.config.invalid_json", configPath).WithCause(err)
		}
		return Config{}, apperrors.Config("error.config.validation_failed", configPath).WithCause(err)
	}
	return cfg, nil
}

func Save(configPath string, cfg Config) error {
	if configPath == "" {
		configPath = paths.Default().ConfigFile
	}
	if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.WriteFile(configPath, data, 0o600); err != nil {
		return err
	}
	_ = os.Chmod(configPath, 0o600)
	return nil
}

func parse(data []byte) (Config, error) {
	if len(data) == 0 {
		return Config{}, errors.New("config file is empty")
	}
	var raw rawConfig
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return Config{}, err
	}

	cfg := Default()

	rawModel := rawModelConfig{}
	if raw.LLM != nil {
		if err := strictUnmarshal(*raw.LLM, &rawModel); err != nil {
			return Config{}, err
		}
	}
	provider := DefaultProvider
	if rawModel.Provider != nil {
		provider = *rawModel.Provider
	}
	cfg.LLM = applyModelDefaults(provider, rawModel)
	if err := mergeSection(raw.Classifier, &cfg.Classifier); err != nil {
		return Config{}, err
	}

	if err := mergeSection(raw.Safety, &cfg.Safety); err != nil {
		return Config{}, err
	}
	if err := mergeSection(raw.Context, &cfg.Context); err != nil {
		return Config{}, err
	}
	if err := mergeSection(raw.Stdin, &cfg.Stdin); err != nil {
		return Config{}, err
	}

	rawHistory := struct {
		Enabled               *bool   `json:"enabled,omitempty"`
		Path                  *string `json:"path,omitempty"`
		MaxStdoutPreviewBytes *int    `json:"maxStdoutPreviewBytes,omitempty"`
		MaxStderrPreviewBytes *int    `json:"maxStderrPreviewBytes,omitempty"`
		MaxBytes              *int    `json:"maxBytes,omitempty"`
	}{}
	if raw.History != nil {
		if err := strictUnmarshal(*raw.History, &rawHistory); err != nil {
			return Config{}, err
		}
		if rawHistory.Enabled != nil {
			cfg.History.Enabled = *rawHistory.Enabled
		}
		if rawHistory.Path != nil && *rawHistory.Path != "" {
			cfg.History.Path = *rawHistory.Path
		}
		if rawHistory.MaxStdoutPreviewBytes != nil {
			cfg.History.MaxStdoutPreviewBytes = *rawHistory.MaxStdoutPreviewBytes
		}
		if rawHistory.MaxStderrPreviewBytes != nil {
			cfg.History.MaxStderrPreviewBytes = *rawHistory.MaxStderrPreviewBytes
		}
		if rawHistory.MaxBytes != nil {
			cfg.History.MaxBytes = *rawHistory.MaxBytes
		}
	}

	// compact persists in config files written before the setting was removed;
	// tolerate and ignore it.
	rawUI := struct {
		Mode     *string `json:"mode,omitempty"`
		Color    *string `json:"color,omitempty"`
		Language *string `json:"language,omitempty"`
		Mouse    *string `json:"mouse,omitempty"`
		Compact  *bool   `json:"compact,omitempty"`
	}{}
	if raw.UI != nil {
		if err := strictUnmarshal(*raw.UI, &rawUI); err != nil {
			return Config{}, err
		}
		if rawUI.Mode != nil {
			cfg.UI.Mode = *rawUI.Mode
		}
		if rawUI.Color != nil {
			cfg.UI.Color = *rawUI.Color
		}
		if rawUI.Language != nil {
			cfg.UI.Language = *rawUI.Language
		}
		if rawUI.Mouse != nil {
			cfg.UI.Mouse = *rawUI.Mouse
		}
	}

	if err := validate(cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func mergeSection(raw *json.RawMessage, target any) error {
	if raw == nil {
		return nil
	}
	return strictUnmarshal(*raw, target)
}

func strictUnmarshal(data json.RawMessage, target any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode(target)
}

func applyModelDefaults(p LLMProvider, raw rawModelConfig) ModelConfig {
	model := DefaultModel(p)
	if raw.Model != nil && *raw.Model != "" {
		model.Model = *raw.Model
	}
	if raw.APIKeyEnv != nil {
		model.APIKeyEnv = raw.APIKeyEnv
	}
	model.APIKey = raw.APIKey
	if raw.BaseURL != nil {
		model.BaseURL = raw.BaseURL
	}
	if raw.TimeoutMs != nil {
		model.TimeoutMs = *raw.TimeoutMs
	}
	if raw.Capabilities != nil {
		model.Capabilities = *raw.Capabilities
	}
	return model
}

func validate(cfg Config) error {
	if cfg.LLM.Model == "" {
		return apperrors.Schema("error.config.llm_model_required")
	}
	switch cfg.LLM.Provider {
	case ProviderOpenAI, ProviderAnthropic, ProviderOpenAICompatible:
	default:
		return apperrors.Schema("error.config.llm_provider_invalid")
	}
	if cfg.LLM.TimeoutMs < 1000 || cfg.LLM.TimeoutMs > 120000 {
		return apperrors.Schema("error.config.llm_timeout_range", cfg.LLM.TimeoutMs)
	}
	if cfg.Classifier.TimeoutMs != 0 && (cfg.Classifier.TimeoutMs < 1000 || cfg.Classifier.TimeoutMs > 120000) {
		return apperrors.Schema("error.config.classifier_timeout_range", cfg.Classifier.TimeoutMs)
	}
	if cfg.Classifier.Model != "" && strings.TrimSpace(cfg.Classifier.Model) == "" {
		return apperrors.Schema("error.config.classifier_model_blank")
	}
	if cfg.Stdin.MaxBytes <= 0 || cfg.Stdin.MaxBytes > 1024*1024 {
		return apperrors.Schema("error.config.stdin_max_bytes_range", cfg.Stdin.MaxBytes)
	}
	if cfg.Stdin.HistoryPreviewBytes <= 0 || cfg.Stdin.HistoryPreviewBytes > 65536 {
		return apperrors.Schema("error.config.stdin_preview_range", cfg.Stdin.HistoryPreviewBytes)
	}
	if cfg.History.MaxStdoutPreviewBytes <= 0 || cfg.History.MaxStdoutPreviewBytes > 1024*1024 {
		return apperrors.Schema("error.config.history_stdout_preview_range", cfg.History.MaxStdoutPreviewBytes)
	}
	if cfg.History.MaxStderrPreviewBytes <= 0 || cfg.History.MaxStderrPreviewBytes > 1024*1024 {
		return apperrors.Schema("error.config.history_stderr_preview_range", cfg.History.MaxStderrPreviewBytes)
	}
	if cfg.History.MaxBytes < minHistoryBytes || cfg.History.MaxBytes > maxHistoryBytes {
		return apperrors.Schema("error.config.history_max_bytes_range", minHistoryBytes, maxHistoryBytes, cfg.History.MaxBytes)
	}
	switch cfg.UI.Mode {
	case "auto", "rich", "plain":
	default:
		return apperrors.Schema("error.config.ui_mode_invalid")
	}
	switch cfg.UI.Color {
	case "auto", "always", "never":
	default:
		return apperrors.Schema("error.config.ui_color_invalid")
	}
	switch cfg.UI.Language {
	case "auto", "en", "ko", "ja":
	default:
		return apperrors.Schema("error.config.ui_language_invalid")
	}
	switch cfg.UI.Mouse {
	case "auto", "on", "off":
	default:
		return apperrors.Schema("error.config.ui_mouse_invalid")
	}
	return nil
}

// MergeModel replaces the model settings. A classifier model belongs to the
// provider it was chosen for, so it is dropped when the provider changes.
func MergeModel(cfg Config, model ModelConfig) Config {
	if cfg.LLM.Provider != model.Provider {
		cfg.Classifier.Model = ""
	}
	cfg.LLM = model
	return cfg
}

func ClassifierModel(cfg Config) ModelConfig {
	model := cfg.LLM
	if cfg.Classifier.Model != "" {
		model.Model = cfg.Classifier.Model
	}
	if cfg.Classifier.TimeoutMs != 0 {
		model.TimeoutMs = cfg.Classifier.TimeoutMs
	}
	return model
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	v := s
	return &v
}
