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

	"github.com/hwasub/neoask/internal/config"
	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/paths"
	"github.com/hwasub/neoask/internal/redact"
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
	apply, ok := configKeySetters[key]
	if !ok {
		return apperrors.Config("config.error.unknown_key", key)
	}
	if !apply(cfg, raw) {
		return apperrors.Config("config.error.invalid_value", key, raw)
	}
	return nil
}

// keySetter writes raw into cfg and returns false on a parse / range error.
// The key itself is only known to setConfigKey, which formats the error.
type keySetter func(cfg *config.Config, raw string) bool

func setBool(set func(*config.Config, bool)) keySetter {
	return func(cfg *config.Config, raw string) bool {
		b, err := parseBool(raw)
		if err != nil {
			return false
		}
		set(cfg, b)
		return true
	}
}

func setInt(set func(*config.Config, int)) keySetter {
	return func(cfg *config.Config, raw string) bool {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return false
		}
		set(cfg, n)
		return true
	}
}

func setNonEmptyString(set func(*config.Config, string)) keySetter {
	return func(cfg *config.Config, raw string) bool {
		if raw == "" {
			return false
		}
		set(cfg, raw)
		return true
	}
}

func setString(set func(*config.Config, string)) keySetter {
	return func(cfg *config.Config, raw string) bool {
		set(cfg, raw)
		return true
	}
}

func setStringPtr(set func(*config.Config, *string)) keySetter {
	return func(cfg *config.Config, raw string) bool {
		v := raw
		set(cfg, &v)
		return true
	}
}

func setEnum(set func(*config.Config, string), allowed ...string) keySetter {
	return func(cfg *config.Config, raw string) bool {
		for _, a := range allowed {
			if raw == a {
				set(cfg, raw)
				return true
			}
		}
		return false
	}
}

var configKeySetters = map[string]keySetter{
	"llm.provider": setEnum(func(c *config.Config, v string) { c.LLM.Provider = config.LLMProvider(v) },
		"openai", "anthropic", "openai-compatible"),
	"llm.model":     setNonEmptyString(func(c *config.Config, v string) { c.LLM.Model = v }),
	"llm.apiKeyEnv": setStringPtr(func(c *config.Config, v *string) { c.LLM.APIKeyEnv = v }),
	"llm.baseUrl":   setStringPtr(func(c *config.Config, v *string) { c.LLM.BaseURL = v }),
	"llm.timeoutMs": setInt(func(c *config.Config, v int) { c.LLM.TimeoutMs = v }),

	"safety.engine":                       setEnum(func(c *config.Config, v string) { c.Safety.Engine = v }, "tirith", "fallback"),
	"safety.tirithPath":                   setString(func(c *config.Config, v string) { c.Safety.TirithPath = v }),
	"safety.checkTimeoutMs":               setInt(func(c *config.Config, v int) { c.Safety.CheckTimeoutMs = v }),
	"safety.fallbackEnabled":              setBool(func(c *config.Config, v bool) { c.Safety.FallbackEnabled = v }),
	"safety.downloadIfMissing":            setBool(func(c *config.Config, v bool) { c.Safety.DownloadIfMissing = v }),
	"safety.allowExecutionOnSafetyError":  setBool(func(c *config.Config, v bool) { c.Safety.AllowExecutionOnSafetyError = v }),

	"execution.confirmBeforeExecute":           setBool(func(c *config.Config, v bool) { c.Execution.ConfirmBeforeExecute = v }),
	"execution.allowShellMode":                 setBool(func(c *config.Config, v bool) { c.Execution.AllowShellMode = v }),
	"execution.requireTypedConfirmationForWarn": setBool(func(c *config.Config, v bool) { c.Execution.RequireTypedConfirmationForWarn = v }),
	"execution.blockOnSafetyBlock":             setBool(func(c *config.Config, v bool) { c.Execution.BlockOnSafetyBlock = v }),

	"context.enabled":               setBool(func(c *config.Config, v bool) { c.Context.Enabled = v }),
	"context.includeGit":            setBool(func(c *config.Config, v bool) { c.Context.IncludeGit = v }),
	"context.includePackageScripts": setBool(func(c *config.Config, v bool) { c.Context.IncludePackageScripts = v }),

	"stdin.enabled":             setBool(func(c *config.Config, v bool) { c.Stdin.Enabled = v }),
	"stdin.maxBytes":            setInt(func(c *config.Config, v int) { c.Stdin.MaxBytes = v }),
	"stdin.historyPreviewBytes": setInt(func(c *config.Config, v int) { c.Stdin.HistoryPreviewBytes = v }),

	"history.enabled":                setBool(func(c *config.Config, v bool) { c.History.Enabled = v }),
	"history.path":                   setNonEmptyString(func(c *config.Config, v string) { c.History.Path = v }),
	"history.maxStdoutPreviewBytes":  setInt(func(c *config.Config, v int) { c.History.MaxStdoutPreviewBytes = v }),
	"history.maxStderrPreviewBytes":  setInt(func(c *config.Config, v int) { c.History.MaxStderrPreviewBytes = v }),

	"ui.mode":    setEnum(func(c *config.Config, v string) { c.UI.Mode = v }, "auto", "rich", "plain"),
	"ui.color":   setEnum(func(c *config.Config, v string) { c.UI.Color = v }, "auto", "always", "never"),
	"ui.compact": setBool(func(c *config.Config, v bool) { c.UI.Compact = v }),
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

// redactConfigForDisplay replaces the API key with [REDACTED] for display.
func redactConfigForDisplay(cfg config.Config) config.Config {
	if cfg.LLM.APIKey != nil && *cfg.LLM.APIKey != "" {
		v := "[REDACTED]"
		cfg.LLM.APIKey = &v
	}
	return cfg
}
