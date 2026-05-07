package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/sheeki03/neoask/internal/config"
	apperrors "github.com/sheeki03/neoask/internal/errors"
	"github.com/sheeki03/neoask/internal/i18n"
	"github.com/sheeki03/neoask/internal/paths"
	"github.com/sheeki03/neoask/internal/redact"
)

// pathDir returns the parent directory of `p`. Trivial helper kept private to
// this package because filepath.Dir is platform-aware and we want to be
// explicit at call sites.
func pathDir(p string) string { return filepath.Dir(p) }

// ConfigOptions selects the subaction to run.
type ConfigOptions struct {
	// ConfigPath optionally overrides the default location.
	ConfigPath string
}

// RunConfigPath prints the absolute path of the config file.
func RunConfigPath(opts ConfigOptions, stdout io.Writer) error {
	fmt.Fprintln(stdout, configPathOr(opts.ConfigPath))
	return nil
}

// RunConfigShow prints the effective config (with API key redacted).
func RunConfigShow(opts ConfigOptions, stdout, stderr io.Writer) error {
	cfg, err := config.Load(configPathOr(opts.ConfigPath))
	if err != nil {
		fmt.Fprintln(stderr, redact.Text(apperrors.FormatUserFacing(err)))
		return err
	}
	display := redactConfigForDisplay(cfg)
	body, _ := json.MarshalIndent(display, "", "  ")
	fmt.Fprintln(stdout, redact.Text(string(body)))
	return nil
}

// RunConfigGet prints the value of a single dotted key.
func RunConfigGet(opts ConfigOptions, key string, stdout, stderr io.Writer) error {
	cfg, err := config.Load(configPathOr(opts.ConfigPath))
	if err != nil {
		fmt.Fprintln(stderr, redact.Text(apperrors.FormatUserFacing(err)))
		return err
	}
	value, ok := lookupConfigKey(cfg, key)
	if !ok {
		e := apperrors.Config("config.error.unknown_key", key)
		fmt.Fprintln(stderr, e.Error())
		return e
	}
	if isAPIKeyKey(key) {
		// Never echo a stored API key, even to stdout.
		if value == nil || value == "" {
			fmt.Fprintln(stdout, "null")
			return nil
		}
		fmt.Fprintln(stdout, "[REDACTED]")
		return nil
	}
	body, _ := json.Marshal(value)
	fmt.Fprintln(stdout, redact.Text(string(body)))
	return nil
}

// RunConfigSet writes a new value for the given dotted key. The full config is
// re-validated against the schema before persistence.
func RunConfigSet(opts ConfigOptions, key, rawValue string, stdout, stderr io.Writer) error {
	if isAPIKeyKey(key) {
		// Security: never persist API keys to disk via the CLI.
		e := apperrors.Config("config.error.api_key_inline_forbidden")
		fmt.Fprintln(stderr, e.Error())
		return e
	}
	configPath := configPathOr(opts.ConfigPath)
	cfg, err := config.Load(configPath)
	if err != nil {
		fmt.Fprintln(stderr, redact.Text(apperrors.FormatUserFacing(err)))
		return err
	}
	if err := setConfigKey(&cfg, key, rawValue); err != nil {
		fmt.Fprintln(stderr, err.Error())
		return err
	}
	// Round-trip via JSON so that the schema validator catches the new value.
	body, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if dir := pathDir(configPath); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	tmpPath := configPath + ".tmp"
	if err := os.WriteFile(tmpPath, body, 0o600); err != nil {
		return err
	}
	revalidated, err := config.Load(tmpPath)
	_ = os.Remove(tmpPath)
	if err != nil {
		fmt.Fprintln(stderr, redact.Text(apperrors.FormatUserFacing(err)))
		return err
	}
	if err := config.Save(configPath, revalidated); err != nil {
		fmt.Fprintln(stderr, err.Error())
		return err
	}
	fmt.Fprintln(stdout, i18n.T("config.set.persisted", key, rawValue, configPath))
	return nil
}

// RunConfigReset deletes the config file (so subsequent loads return defaults).
func RunConfigReset(opts ConfigOptions, stdout, stderr io.Writer) error {
	configPath := configPathOr(opts.ConfigPath)
	err := os.Remove(configPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintln(stdout, i18n.T("config.reset.no_file", configPath))
			return nil
		}
		fmt.Fprintln(stderr, err.Error())
		return err
	}
	fmt.Fprintln(stdout, i18n.T("config.reset.removed", configPath))
	return nil
}

func configPathOr(p string) string {
	if p != "" {
		return p
	}
	return paths.Default().ConfigFile
}

func isAPIKeyKey(key string) bool {
	return key == "llm.apiKey"
}

// lookupConfigKey supports dotted keys like "llm.provider", "history.enabled".
func lookupConfigKey(cfg config.Config, key string) (any, bool) {
	parts := strings.Split(key, ".")
	if len(parts) == 0 {
		return nil, false
	}
	body, _ := json.Marshal(cfg)
	var generic map[string]any
	if err := json.Unmarshal(body, &generic); err != nil {
		return nil, false
	}
	var current any = generic
	for _, p := range parts {
		m, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		v, exists := m[p]
		if !exists {
			return nil, false
		}
		current = v
	}
	return current, true
}

// setConfigKey mutates cfg in place. Only known scalar keys are accepted; the
// caller follows up with full schema validation.
func setConfigKey(cfg *config.Config, key, raw string) error {
	switch key {
	case "llm.provider":
		switch raw {
		case "openai", "anthropic", "openai-compatible":
			cfg.LLM.Provider = config.LLMProvider(raw)
		default:
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
	case "llm.model":
		if raw == "" {
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
		cfg.LLM.Model = raw
	case "llm.apiKeyEnv":
		v := raw
		cfg.LLM.APIKeyEnv = &v
	case "llm.baseUrl":
		v := raw
		cfg.LLM.BaseURL = &v
	case "llm.timeoutMs":
		n, err := strconv.Atoi(raw)
		if err != nil {
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
		cfg.LLM.TimeoutMs = n
	case "safety.engine":
		switch raw {
		case "tirith", "fallback":
			cfg.Safety.Engine = raw
		default:
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
	case "safety.tirithPath":
		cfg.Safety.TirithPath = raw
	case "safety.checkTimeoutMs":
		n, err := strconv.Atoi(raw)
		if err != nil {
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
		cfg.Safety.CheckTimeoutMs = n
	case "safety.fallbackEnabled":
		b, err := parseBool(raw)
		if err != nil {
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
		cfg.Safety.FallbackEnabled = b
	case "safety.downloadIfMissing":
		b, err := parseBool(raw)
		if err != nil {
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
		cfg.Safety.DownloadIfMissing = b
	case "safety.allowExecutionOnSafetyError":
		b, err := parseBool(raw)
		if err != nil {
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
		cfg.Safety.AllowExecutionOnSafetyError = b
	case "execution.confirmBeforeExecute":
		b, err := parseBool(raw)
		if err != nil {
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
		cfg.Execution.ConfirmBeforeExecute = b
	case "execution.allowShellMode":
		b, err := parseBool(raw)
		if err != nil {
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
		cfg.Execution.AllowShellMode = b
	case "execution.requireTypedConfirmationForWarn":
		b, err := parseBool(raw)
		if err != nil {
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
		cfg.Execution.RequireTypedConfirmationForWarn = b
	case "execution.blockOnSafetyBlock":
		b, err := parseBool(raw)
		if err != nil {
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
		cfg.Execution.BlockOnSafetyBlock = b
	case "context.enabled":
		b, err := parseBool(raw)
		if err != nil {
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
		cfg.Context.Enabled = b
	case "context.includeGit":
		b, err := parseBool(raw)
		if err != nil {
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
		cfg.Context.IncludeGit = b
	case "context.includePackageScripts":
		b, err := parseBool(raw)
		if err != nil {
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
		cfg.Context.IncludePackageScripts = b
	case "stdin.enabled":
		b, err := parseBool(raw)
		if err != nil {
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
		cfg.Stdin.Enabled = b
	case "stdin.maxBytes":
		n, err := strconv.Atoi(raw)
		if err != nil {
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
		cfg.Stdin.MaxBytes = n
	case "stdin.historyPreviewBytes":
		n, err := strconv.Atoi(raw)
		if err != nil {
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
		cfg.Stdin.HistoryPreviewBytes = n
	case "history.enabled":
		b, err := parseBool(raw)
		if err != nil {
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
		cfg.History.Enabled = b
	case "history.path":
		if raw == "" {
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
		cfg.History.Path = raw
	case "history.maxStdoutPreviewBytes":
		n, err := strconv.Atoi(raw)
		if err != nil {
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
		cfg.History.MaxStdoutPreviewBytes = n
	case "history.maxStderrPreviewBytes":
		n, err := strconv.Atoi(raw)
		if err != nil {
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
		cfg.History.MaxStderrPreviewBytes = n
	case "ui.mode":
		switch raw {
		case "auto", "rich", "plain":
			cfg.UI.Mode = raw
		default:
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
	case "ui.color":
		switch raw {
		case "auto", "always", "never":
			cfg.UI.Color = raw
		default:
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
	case "ui.compact":
		b, err := parseBool(raw)
		if err != nil {
			return apperrors.Config("config.error.invalid_value", key, raw)
		}
		cfg.UI.Compact = b
	default:
		return apperrors.Config("config.error.unknown_key", key)
	}
	return nil
}

func parseBool(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "1", "yes", "on":
		return true, nil
	case "false", "0", "no", "off":
		return false, nil
	default:
		return false, errors.New("not a boolean")
	}
}

// redactConfigForDisplay mirrors the TS helper of the same name.
func redactConfigForDisplay(cfg config.Config) config.Config {
	if cfg.LLM.APIKey != nil && *cfg.LLM.APIKey != "" {
		v := "[REDACTED]"
		cfg.LLM.APIKey = &v
	}
	return cfg
}
