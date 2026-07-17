// Package commands holds the bodies of every neoask subcommand. The Cobra
// wiring in internal/cli is kept thin: it parses flags and calls the Run* entry
// points here. Side-effects (printing, exit codes) flow through io.Writers
// passed in by the caller so the commands stay testable.
package commands

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/hwasub/neoask/internal/config"
	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/paths"
	"github.com/hwasub/neoask/internal/platform"
	"github.com/hwasub/neoask/internal/redact"
	"github.com/hwasub/neoask/internal/safety"
	"github.com/hwasub/neoask/internal/version"
)

// DoctorOptions controls runDoctor behavior.
type DoctorOptions struct {
	Offline bool
	// ConfigPath optionally overrides the default location.
	ConfigPath string
	// LookupEnv optionally overrides os.LookupEnv (used by tests).
	LookupEnv func(key string) (string, bool)
	// LLMBuilder allows tests to inject a fake backend.
	LLMBuilder func(cfg config.ModelConfig) (llm.LLMBackend, error)
	// Now overrides time.Now (tests).
	Now func() time.Time
}

// RunDoctor runs the doctor diagnostics, writing each line to stdout. Returns
// an error only on truly catastrophic failures (e.g., unable to allocate
// buffers); user-facing per-check failures are reported as lines, not errors.
func RunDoctor(ctx context.Context, opts DoctorOptions, stdout, stderr io.Writer) error {
	lookup := opts.LookupEnv
	if lookup == nil {
		lookup = os.LookupEnv
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}

	configPath := opts.ConfigPath
	if configPath == "" {
		configPath = paths.Default().ConfigFile
	}

	lines := []string{
		i18n.T("doctor.line.version", version.Version),
		i18n.T("doctor.line.platform", platform.Summary()),
	}

	cfg, configErr := config.Load(configPath)
	if configErr != nil {
		// Distinguish "missing" vs "invalid": Load() already returns
		// defaults+nil when file is missing, so a non-nil err means parse / schema
		// failure.
		lines = append(lines, i18n.T("doctor.line.config_invalid", apperrors.FormatUserFacing(configErr)))
		lines = append(lines, i18n.T("doctor.hint.config"))
	} else {
		if _, err := os.Stat(configPath); err != nil {
			lines = append(lines, i18n.T("doctor.line.config_missing", configPath))
			lines = append(lines, i18n.T("doctor.hint.config"))
		} else {
			lines = append(lines, i18n.T("doctor.line.config_path", configPath))
		}
	}
	lines = append(lines, i18n.T("doctor.line.history_path", cfg.History.Path))
	classifierModel := config.ClassifierModel(cfg)
	lines = append(lines, i18n.T("doctor.line.classifier_model", classifierModel.Provider, classifierModel.Model))

	// API key presence
	switch {
	case cfg.LLM.APIKey != nil && *cfg.LLM.APIKey != "":
		lines = append(lines, i18n.T("doctor.line.api_key_inline"))
	case cfg.LLM.APIKeyEnv != nil && *cfg.LLM.APIKeyEnv != "":
		envName := *cfg.LLM.APIKeyEnv
		if v, ok := lookup(envName); ok && v != "" {
			lines = append(lines, i18n.T("doctor.line.api_key_present", envName))
		} else {
			lines = append(lines, i18n.T("doctor.line.api_key_missing", envName))
			lines = append(lines, i18n.T("doctor.hint.api_key", envName))
		}
	default:
		lines = append(lines, i18n.T("doctor.line.api_key_missing", "(no env name configured)"))
		lines = append(lines, i18n.T("doctor.hint.api_key", "OPENROUTER_API_KEY"))
	}

	llmFailed := false
	classifierFailed := false
	// LLM connectivity probe
	if opts.Offline {
		lines = append(lines, i18n.T("doctor.line.llm_skipped"))
		lines = append(lines, i18n.T("doctor.line.classifier_skipped"))
	} else {
		probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		builder := opts.LLMBuilder
		if builder == nil {
			builder = func(c config.ModelConfig) (llm.LLMBackend, error) {
				return llm.CreateLLMBackend(c, llm.RegistryOptions{Env: llm.OSEnv()})
			}
		}
		backend, err := builder(cfg.LLM)
		if err != nil {
			lines = append(lines, i18n.T("doctor.line.llm_failed", redact.Text(err.Error())))
			llmFailed = true
		} else {
			res, err := backend.ValidateConfig(probeCtx, cfg.LLM)
			switch {
			case err != nil:
				lines = append(lines, i18n.T("doctor.line.llm_failed", redact.Text(err.Error())))
				llmFailed = true
			case res.OK:
				lines = append(lines, i18n.T("doctor.line.llm_ok", res.Message))
			default:
				lines = append(lines, i18n.T("doctor.line.llm_failed", redact.Text(res.Message)))
				llmFailed = true
			}
		}
		cancel()

		classifierCtx, classifierCancel := context.WithTimeout(ctx, 5*time.Second)
		classifierBackend, err := builder(classifierModel)
		if err != nil {
			lines = append(lines, i18n.T("doctor.line.classifier_failed", redact.Text(err.Error())))
			classifierFailed = true
		} else {
			res, err := classifierBackend.ValidateConfig(classifierCtx, classifierModel)
			switch {
			case err != nil:
				lines = append(lines, i18n.T("doctor.line.classifier_failed", redact.Text(err.Error())))
				classifierFailed = true
			case res.OK:
				lines = append(lines, i18n.T("doctor.line.classifier_ok", res.Message))
			default:
				lines = append(lines, i18n.T("doctor.line.classifier_failed", redact.Text(res.Message)))
				classifierFailed = true
			}
		}
		classifierCancel()
	}
	if llmFailed || classifierFailed {
		lines = append(lines, i18n.T("doctor.hint.llm"))
	}

	engine := safety.NewNativeSafetyEngine()
	lines = append(lines, i18n.T("doctor.line.safety_engine", engine.Name()))
	lines = append(lines, i18n.T("doctor.line.native_mandatory"))
	lines = append(lines, i18n.T("doctor.line.native_rule_count", engine.RuleCount()))
	smoke, err := engine.CheckCommand(ctx, "git status")
	if err != nil {
		lines = append(lines, i18n.T("doctor.line.native_smoke", err.Error()))
	} else {
		lines = append(lines, i18n.T("doctor.line.native_smoke", string(smoke.Verdict)))
	}

	// History dir writability probe
	if err := probeHistoryWritable(cfg.History.Path); err != nil {
		lines = append(lines, i18n.T("doctor.line.history_unwritable", err.Error()))
		lines = append(lines, i18n.T("doctor.hint.history"))
	} else {
		lines = append(lines, i18n.T("doctor.line.history_writable"))
	}

	for _, line := range lines {
		fmt.Fprintln(stdout, line)
	}
	_ = stderr
	_ = now
	return nil
}

func probeHistoryWritable(historyPath string) error {
	dir := filepath.Dir(historyPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	probe := filepath.Join(dir, ".neoask-write-test")
	if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
		return err
	}
	_ = os.Remove(probe)
	return nil
}
