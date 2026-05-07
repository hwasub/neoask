package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	apperrors "github.com/sheeki03/neoask/internal/errors"
	"github.com/sheeki03/neoask/internal/paths"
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
	Engine                      string `json:"engine"`
	TirithPath                  string `json:"tirithPath"`
	DownloadIfMissing           bool   `json:"downloadIfMissing"`
	CheckTimeoutMs              int    `json:"checkTimeoutMs"`
	FallbackEnabled             bool   `json:"fallbackEnabled"`
	AllowExecutionOnSafetyError bool   `json:"allowExecutionOnSafetyError"`
}

type ExecutionConfig struct {
	ConfirmBeforeExecute            bool `json:"confirmBeforeExecute"`
	AllowShellMode                  bool `json:"allowShellMode"`
	RequireTypedConfirmationForWarn bool `json:"requireTypedConfirmationForWarn"`
	BlockOnSafetyBlock              bool `json:"blockOnSafetyBlock"`
}

type ContextConfig struct {
	Enabled                bool `json:"enabled"`
	IncludeGit             bool `json:"includeGit"`
	IncludePackageScripts  bool `json:"includePackageScripts"`
}

type StdinConfig struct {
	Enabled              bool `json:"enabled"`
	MaxBytes             int  `json:"maxBytes"`
	HistoryPreviewBytes  int  `json:"historyPreviewBytes"`
}

type HistoryConfig struct {
	Enabled                bool   `json:"enabled"`
	Path                   string `json:"path"`
	MaxStdoutPreviewBytes  int    `json:"maxStdoutPreviewBytes"`
	MaxStderrPreviewBytes  int    `json:"maxStderrPreviewBytes"`
}

type UIConfig struct {
	Mode    string `json:"mode"`
	Color   string `json:"color"`
	Compact bool   `json:"compact"`
}

type Config struct {
	LLM       ModelConfig     `json:"llm"`
	Safety    SafetyConfig    `json:"safety"`
	Execution ExecutionConfig `json:"execution"`
	Context   ContextConfig   `json:"context"`
	Stdin     StdinConfig     `json:"stdin"`
	History   HistoryConfig   `json:"history"`
	UI        UIConfig        `json:"ui"`
}

type rawConfig struct {
	LLM       *json.RawMessage `json:"llm,omitempty"`
	Safety    *json.RawMessage `json:"safety,omitempty"`
	Execution *json.RawMessage `json:"execution,omitempty"`
	Context   *json.RawMessage `json:"context,omitempty"`
	Stdin     *json.RawMessage `json:"stdin,omitempty"`
	History   *json.RawMessage `json:"history,omitempty"`
	UI        *json.RawMessage `json:"ui,omitempty"`
	// Reject unknown top-level keys via DisallowUnknownFields.
}

type rawModelConfig struct {
	Provider     *LLMProvider           `json:"provider,omitempty"`
	Model        *string                `json:"model,omitempty"`
	APIKeyEnv    *string                `json:"apiKeyEnv,omitempty"`
	APIKey       *string                `json:"apiKey,omitempty"`
	BaseURL      *string                `json:"baseUrl,omitempty"`
	TimeoutMs    *int                   `json:"timeoutMs,omitempty"`
	Capabilities *ProviderCapabilities  `json:"capabilities,omitempty"`
}

func Default() Config {
	return Config{
		LLM:       defaultModel(DefaultProvider),
		Safety:    defaultSafety(),
		Execution: defaultExecution(),
		Context:   defaultContext(),
		Stdin:     defaultStdin(),
		History:   defaultHistory(),
		UI:        defaultUI(),
	}
}

func defaultModel(p LLMProvider) ModelConfig {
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
	return SafetyConfig{
		Engine:                      "tirith",
		TirithPath:                  "auto",
		DownloadIfMissing:           false,
		CheckTimeoutMs:              3000,
		FallbackEnabled:             true,
		AllowExecutionOnSafetyError: false,
	}
}

func defaultExecution() ExecutionConfig {
	return ExecutionConfig{
		ConfirmBeforeExecute:            true,
		AllowShellMode:                  true,
		RequireTypedConfirmationForWarn: false,
		BlockOnSafetyBlock:              true,
	}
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
	}
}

func defaultUI() UIConfig {
	return UIConfig{
		Mode:    "auto",
		Color:   "auto",
		Compact: false,
	}
}

type ProviderDefaults struct {
	Model        string
	APIKeyEnv    string
	BaseURL      string
	TimeoutMs    int
	Capabilities ProviderCapabilities
}

// ProviderDefaultsFor returns the per-provider defaults applied when the user
// has not specified explicit values. The full provider registry lives in the
// llm package (added in S3); these S1 defaults are deliberately conservative
// and will be replaced when the registry exists.
func ProviderDefaultsFor(p LLMProvider) ProviderDefaults {
	switch p {
	case ProviderOpenAI:
		return ProviderDefaults{
			Model:     "gpt-4o-mini",
			APIKeyEnv: "OPENAI_API_KEY",
			BaseURL:   "",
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
			Model:     "claude-3-5-haiku-latest",
			APIKeyEnv: "ANTHROPIC_API_KEY",
			BaseURL:   "",
			TimeoutMs: 30000,
			Capabilities: ProviderCapabilities{
				StructuredOutput: false,
				ToolUse:          true,
				JSONMode:         false,
				Streaming:        true,
			},
		}
	case ProviderOpenAICompatible:
		fallthrough
	default:
		return ProviderDefaults{
			Model:     "openrouter/auto",
			APIKeyEnv: "OPENROUTER_API_KEY",
			BaseURL:   "https://openrouter.ai/api/v1",
			TimeoutMs: 30000,
			Capabilities: ProviderCapabilities{
				StructuredOutput: false,
				ToolUse:          false,
				JSONMode:         false,
				Streaming:        true,
			},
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
		return Config{}, apperrors.Schema("error.config.validation_failed", configPath).WithCause(err)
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
		return Default(), nil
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

	if err := mergeSection(raw.Safety, &cfg.Safety); err != nil {
		return Config{}, err
	}
	if err := mergeSection(raw.Execution, &cfg.Execution); err != nil {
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
	}

	if err := mergeSection(raw.UI, &cfg.UI); err != nil {
		return Config{}, err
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
	d := ProviderDefaultsFor(p)
	model := d.Model
	if raw.Model != nil && *raw.Model != "" {
		model = *raw.Model
	}
	apiKeyEnv := strPtr(d.APIKeyEnv)
	if raw.APIKeyEnv != nil {
		apiKeyEnv = raw.APIKeyEnv
	}
	var apiKey *string
	if raw.APIKey != nil {
		apiKey = raw.APIKey
	}
	baseURL := strPtr(d.BaseURL)
	if raw.BaseURL != nil {
		baseURL = raw.BaseURL
	}
	timeout := d.TimeoutMs
	if raw.TimeoutMs != nil {
		timeout = *raw.TimeoutMs
	}
	caps := d.Capabilities
	if raw.Capabilities != nil {
		caps = *raw.Capabilities
	}
	return ModelConfig{
		Provider:     p,
		Model:        model,
		APIKeyEnv:    apiKeyEnv,
		APIKey:       apiKey,
		BaseURL:      baseURL,
		TimeoutMs:    timeout,
		Capabilities: caps,
	}
}

func validate(cfg Config) error {
	if cfg.LLM.Model == "" {
		return apperrors.Schema("error.config.validation_failed", "")
	}
	switch cfg.LLM.Provider {
	case ProviderOpenAI, ProviderAnthropic, ProviderOpenAICompatible:
	default:
		return apperrors.Schema("error.config.validation_failed", "")
	}
	if cfg.LLM.TimeoutMs < 1000 || cfg.LLM.TimeoutMs > 120000 {
		return apperrors.Schema("error.config.validation_failed", "")
	}
	if cfg.Safety.CheckTimeoutMs < 500 || cfg.Safety.CheckTimeoutMs > 30000 {
		return apperrors.Schema("error.config.validation_failed", "")
	}
	if cfg.Stdin.MaxBytes <= 0 || cfg.Stdin.MaxBytes > 1024*1024 {
		return apperrors.Schema("error.config.validation_failed", "")
	}
	if cfg.Stdin.HistoryPreviewBytes <= 0 || cfg.Stdin.HistoryPreviewBytes > 65536 {
		return apperrors.Schema("error.config.validation_failed", "")
	}
	if cfg.History.MaxStdoutPreviewBytes <= 0 || cfg.History.MaxStdoutPreviewBytes > 1024*1024 {
		return apperrors.Schema("error.config.validation_failed", "")
	}
	if cfg.History.MaxStderrPreviewBytes <= 0 || cfg.History.MaxStderrPreviewBytes > 1024*1024 {
		return apperrors.Schema("error.config.validation_failed", "")
	}
	switch cfg.UI.Mode {
	case "auto", "rich", "plain":
	default:
		return apperrors.Schema("error.config.validation_failed", "")
	}
	switch cfg.UI.Color {
	case "auto", "always", "never":
	default:
		return apperrors.Schema("error.config.validation_failed", "")
	}
	return nil
}

func MergeModel(cfg Config, model ModelConfig) Config {
	cfg.LLM = model
	return cfg
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	v := s
	return &v
}
