package commands

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/sheeki03/neoask/internal/config"
	apperrors "github.com/sheeki03/neoask/internal/errors"
	"github.com/sheeki03/neoask/internal/i18n"
	"github.com/sheeki03/neoask/internal/llm"
	"github.com/sheeki03/neoask/internal/redact"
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
	// Validate, when true, runs ValidateConfig() on the new backend before save.
	Validate bool
	// LLMBuilder allows tests to inject a fake backend.
	LLMBuilder func(cfg config.ModelConfig) (llm.LLMBackend, error)
}

// RunModel runs the model setup wizard.
func RunModel(ctx context.Context, opts ModelOptions, stdout, stderr io.Writer) error {
	configPath := configPathOr(opts.ConfigPath)
	cfg, err := config.Load(configPath)
	if err != nil {
		fmt.Fprintln(stderr, redact.Text(apperrors.FormatUserFacing(err)))
		return err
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
		e := apperrors.Config("model.error.invalid_provider", string(provider))
		fmt.Fprintln(stderr, e.Error())
		return e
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
				fmt.Fprintln(stderr, err.Error())
				return err
			}
			provider = pickedProvider
			newModel, err = promptDetails(scanner, stdout, stderr, cfg.LLM, provider)
			if err != nil {
				fmt.Fprintln(stderr, err.Error())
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
			fmt.Fprintln(stderr, i18n.T("model.validate_failed", redact.Text(err.Error())))
			return err
		}
		res, err := backend.ValidateConfig(ctx, newModel)
		if err != nil {
			fmt.Fprintln(stderr, i18n.T("model.validate_failed", redact.Text(err.Error())))
			return err
		}
		if !res.OK {
			e := apperrors.Config("model.validate_failed", redact.Text(res.Message))
			fmt.Fprintln(stderr, e.Error())
			return e
		}
		fmt.Fprintln(stdout, i18n.T("model.validate_ok", res.Message))
	} else {
		fmt.Fprintln(stdout, i18n.T("model.validate_skipped"))
	}

	merged := config.MergeModel(cfg, newModel)
	if err := config.Save(configPath, merged); err != nil {
		fmt.Fprintln(stderr, err.Error())
		return err
	}
	fmt.Fprintln(stdout, i18n.T("model.saved", string(provider)))
	return nil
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

func promptDetails(scanner *bufio.Scanner, stdout, _ io.Writer, current config.ModelConfig, provider config.LLMProvider) (config.ModelConfig, error) {
	defaults := llm.GetProviderDefaults(llm.ProviderFromConfig(provider), llm.OSEnv())
	out := applyProviderDefaults(provider, current)

	out.Model = promptString(scanner, stdout, i18n.T("model.prompt.model"), out.Model)

	// API key env name only — never persisted as inline value.
	envName := defaults.APIKeyEnv
	if out.APIKeyEnv != nil {
		envName = *out.APIKeyEnv
	}
	envName = promptString(scanner, stdout, i18n.T("model.prompt.api_key_env"), envName)
	if envName == "" {
		envName = defaults.APIKeyEnv
	}
	out.APIKeyEnv = &envName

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
