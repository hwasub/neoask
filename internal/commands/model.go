package commands

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/hwasub/neoask/internal/config"
	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/redact"
)

// ModelOptions controls the wizard.
type ModelOptions struct {
	ConfigPath string
	// NonInteractive selects provider defaults without prompting.
	NonInteractive bool
	// Provider overrides the prompted provider (used by tests / non-interactive).
	Provider string
	// Stdin overrides os.Stdin (so tests can feed prompts).
	Stdin io.Reader
	// ReadSecret reads a hidden API key from an interactive terminal.
	ReadSecret func() (string, error)
	// LookupEnv optionally overrides os.LookupEnv (used by tests).
	LookupEnv func(key string) (string, bool)
	// Validate, when true, runs ValidateConfig() on the new backend before save.
	Validate bool
	// LLMBuilder allows tests to inject a fake backend.
	LLMBuilder func(cfg config.ModelConfig) (llm.LLMBackend, error)
}

// RunModel runs the model setup wizard.
func RunModel(ctx context.Context, opts ModelOptions, stdout, stderr io.Writer) error {
	_ = stderr
	configPath := configPathOr(opts.ConfigPath)
	cfg, err := config.Load(configPath)
	invalidConfig := false
	if err != nil {
		if _, readErr := os.ReadFile(configPath); readErr != nil {
			return err
		}
		cfg = config.Default()
		invalidConfig = true
	}

	var provider config.LLMProvider
	if opts.Provider != "" {
		provider = config.LLMProvider(opts.Provider)
	} else {
		provider = cfg.LLM.Provider
	}

	switch provider {
	case config.ProviderOpenAI, config.ProviderAnthropic, config.ProviderOpenAICompatible:
	default:
		return apperrors.Config("model.error.invalid_provider", string(provider))
	}

	var newModel config.ModelConfig
	var validate bool
	if opts.NonInteractive {
		newModel = applyProviderDefaults(provider, cfg.LLM)
		fmt.Fprintln(stdout, i18n.T("model.non_interactive_default"))
		validate = false
	} else {
		stdin := opts.Stdin
		if stdin == nil {
			// Defensive: if no stdin is provided, fall back to non-interactive
			// behavior to avoid blocking forever.
			newModel = applyProviderDefaults(provider, cfg.LLM)
			fmt.Fprintln(stdout, i18n.T("model.non_interactive_default"))
		} else {
			scanner := bufio.NewScanner(stdin)
			pickedProvider, err := promptProvider(scanner, stdout, provider)
			if err != nil {
				return err
			}
			provider = pickedProvider
			newModel, err = promptDetails(scanner, stdout, cfg.LLM, provider, opts.ReadSecret, opts.LookupEnv)
			if err != nil {
				return err
			}
			validate = promptYesNo(scanner, stdout, i18n.T("model.prompt.validate"), false)
		}
	}
	if opts.Validate {
		validate = true
	}

	if validate {
		builder := opts.LLMBuilder
		if builder == nil {
			builder = func(c config.ModelConfig) (llm.LLMBackend, error) {
				return llm.CreateLLMBackend(c, llm.RegistryOptions{Env: llm.OSEnv()})
			}
		}
		backend, err := builder(newModel)
		if err != nil {
			return apperrors.Config("model.validate_failed", redact.Text(err.Error())).WithCause(err)
		}
		res, err := backend.ValidateConfig(ctx, newModel)
		if err != nil {
			return apperrors.Config("model.validate_failed", redact.Text(err.Error())).WithCause(err)
		}
		if !res.OK {
			return apperrors.Config("model.validate_failed", redact.Text(res.Message))
		}
		fmt.Fprintln(stdout, i18n.T("model.validate_ok", res.Message))
	} else {
		fmt.Fprintln(stdout, i18n.T("model.validate_skipped"))
	}

	merged := config.MergeModel(cfg, newModel)
	if invalidConfig {
		backupPath, err := backupInvalidConfig(configPath)
		if err != nil {
			return apperrors.Config("model.error.backup_failed", configPath).WithCause(err)
		}
		fmt.Fprintln(stdout, i18n.T("model.invalid_config_backed_up", backupPath))
	}
	if err := config.Save(configPath, merged); err != nil {
		return apperrors.Config("model.error.save_failed", configPath).WithCause(err)
	}
	fmt.Fprintln(stdout, i18n.T("model.saved", string(provider)))
	return nil
}

// RunOnboard configures a provider through the recoverable model wizard.
func RunOnboard(ctx context.Context, opts ModelOptions, stdout, stderr io.Writer) error {
	fmt.Fprintln(stdout, i18n.T("onboard.welcome"))
	if err := RunModel(ctx, opts, stdout, stderr); err != nil {
		return err
	}
	fmt.Fprintln(stdout, i18n.T("onboard.complete"))
	return nil
}

func backupInvalidConfig(configPath string) (string, error) {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return "", err
	}
	for index := 0; ; index++ {
		backupPath := configPath + ".bak"
		if index > 0 {
			backupPath += "." + strconv.Itoa(index)
		}
		file, err := os.OpenFile(backupPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, writeErr := file.Write(data)
		closeErr := file.Close()
		if writeErr != nil {
			return "", writeErr
		}
		if closeErr != nil {
			return "", closeErr
		}
		if err := os.Chmod(backupPath, 0o600); err != nil {
			return "", err
		}
		return backupPath, nil
	}
}

func applyProviderDefaults(provider config.LLMProvider, current config.ModelConfig) config.ModelConfig {
	d := llm.GetProviderDefaults(llm.ProviderFromConfig(provider), llm.OSEnv())
	envName := d.APIKeyEnv
	caps := config.ProviderCapabilities{
		StructuredOutput: d.Capabilities.StructuredOutput,
		ToolUse:          d.Capabilities.ToolUse,
		JSONMode:         d.Capabilities.JSONMode,
		Streaming:        d.Capabilities.Streaming,
	}
	out := config.ModelConfig{
		Provider:     provider,
		Model:        d.Model,
		APIKeyEnv:    &envName,
		APIKey:       nil,
		BaseURL:      d.BaseURL,
		TimeoutMs:    d.TimeoutMs,
		Capabilities: caps,
	}
	// Preserve current settings when staying on the same provider.
	if current.Provider == provider {
		if current.Model != "" {
			out.Model = current.Model
		}
		if current.BaseURL != nil {
			out.BaseURL = current.BaseURL
		}
		if current.TimeoutMs != 0 {
			out.TimeoutMs = current.TimeoutMs
		}
		if current.APIKey != nil && *current.APIKey != "" {
			key := *current.APIKey
			out.APIKey = &key
			emptyEnv := ""
			out.APIKeyEnv = &emptyEnv
		}
	}
	return out
}

func promptProvider(scanner *bufio.Scanner, stdout io.Writer, current config.LLMProvider) (config.LLMProvider, error) {
	fmt.Fprintln(stdout, i18n.T("model.prompt.provider"))
	fmt.Fprintf(stdout, "  1) %s\n", i18n.T("model.prompt.provider_openai"))
	fmt.Fprintf(stdout, "  2) %s\n", i18n.T("model.prompt.provider_anthropic"))
	fmt.Fprintf(stdout, "  3) %s\n", i18n.T("model.prompt.provider_openai_compatible"))
	fmt.Fprintf(stdout, "[%s]: ", string(current))
	if !scanner.Scan() {
		return current, nil
	}
	choice := strings.TrimSpace(scanner.Text())
	switch choice {
	case "":
		return current, nil
	case "1", "openai":
		return config.ProviderOpenAI, nil
	case "2", "anthropic":
		return config.ProviderAnthropic, nil
	case "3", "openai-compatible":
		return config.ProviderOpenAICompatible, nil
	default:
		return "", apperrors.Config("model.error.invalid_provider", choice)
	}
}

func promptDetails(
	scanner *bufio.Scanner,
	stdout io.Writer,
	current config.ModelConfig,
	provider config.LLMProvider,
	readSecret func() (string, error),
	lookupEnv func(string) (string, bool),
) (config.ModelConfig, error) {
	out := applyProviderDefaults(provider, current)

	out.Model = promptString(scanner, stdout, i18n.T("model.prompt.model"), out.Model)

	envName := ""
	if out.APIKeyEnv != nil {
		envName = *out.APIKeyEnv
	}
	key, entered, err := promptAPIKey(scanner, stdout, out.APIKey, envName, readSecret, lookupEnv)
	if err != nil {
		return config.ModelConfig{}, err
	}
	if entered {
		out.APIKey = &key
		emptyEnv := ""
		out.APIKeyEnv = &emptyEnv
	}

	// Base URL only meaningful for openai-compatible.
	if provider == config.ProviderOpenAICompatible {
		baseURL := ""
		if out.BaseURL != nil {
			baseURL = *out.BaseURL
		}
		baseURL = promptString(scanner, stdout, i18n.T("model.prompt.base_url"), baseURL)
		if baseURL != "" {
			out.BaseURL = &baseURL
		}
	}
	return out, nil
}

func promptAPIKey(
	scanner *bufio.Scanner,
	stdout io.Writer,
	current *string,
	envName string,
	readSecret func() (string, error),
	lookupEnv func(string) (string, bool),
) (string, bool, error) {
	lookup := lookupEnv
	if lookup == nil {
		lookup = os.LookupEnv
	}
	envValue := ""
	if envName != "" {
		if v, ok := lookup(envName); ok {
			envValue = v
		}
	}

	label := i18n.T("model.prompt.api_key")
	switch {
	case current != nil && *current != "":
		label = i18n.T("model.prompt.api_key_keep")
	case envName != "" && envValue != "":
		label = i18n.T("model.prompt.api_key_env", envName)
	}
	fmt.Fprint(stdout, label+" ")

	var value string
	if readSecret != nil {
		secret, err := readSecret()
		fmt.Fprintln(stdout)
		if err != nil {
			return "", false, apperrors.Config("model.error.api_key_read_failed").WithCause(err)
		}
		value = strings.TrimSpace(secret)
	} else {
		if !scanner.Scan() {
			return "", false, nil
		}
		value = strings.TrimSpace(scanner.Text())
	}

	if value != "" {
		return value, true, nil
	}
	if current != nil && *current != "" {
		return *current, false, nil
	}
	if envName != "" {
		if envValue != "" {
			fmt.Fprintln(stdout, i18n.T("model.api_key_from_env", envName))
			return "", false, nil
		}
		return "", false, apperrors.Config("model.error.api_key_required", envName)
	}
	return "", false, apperrors.Config("model.error.api_key_required", "an API key environment variable")
}

func promptString(scanner *bufio.Scanner, stdout io.Writer, label, def string) string {
	if def == "" {
		fmt.Fprintf(stdout, "%s ", label)
	} else {
		fmt.Fprintf(stdout, "%s [%s] ", label, def)
	}
	if !scanner.Scan() {
		return def
	}
	v := strings.TrimSpace(scanner.Text())
	if v == "" {
		return def
	}
	return v
}

func promptYesNo(scanner *bufio.Scanner, stdout io.Writer, label string, def bool) bool {
	suffix := "[y/N]"
	if def {
		suffix = "[Y/n]"
	}
	fmt.Fprintf(stdout, "%s %s ", label, suffix)
	if !scanner.Scan() {
		return def
	}
	v := strings.ToLower(strings.TrimSpace(scanner.Text()))
	if v == "" {
		return def
	}
	return v == "y" || v == "yes"
}
