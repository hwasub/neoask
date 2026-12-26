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
	"github.com/hwasub/neoask/internal/history"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/paths"
	"github.com/hwasub/neoask/internal/platform"
	"github.com/hwasub/neoask/internal/redact"
	"github.com/hwasub/neoask/internal/safety"
	"github.com/hwasub/neoask/internal/ui"
	"github.com/hwasub/neoask/internal/version"
)

// DoctorOptions controls runDoctor behavior.
type DoctorOptions struct {
	Offline bool
	// Styled enables glyph + color rendering; badges and plain text otherwise.
	Styled bool
	// Optional configuration and history file overrides.
	ConfigPath  string
	HistoryPath string
	// LookupEnv optionally overrides os.LookupEnv (used by tests).
	LookupEnv func(key string) (string, bool)
	// LLMBuilder allows tests to inject a fake backend.
	LLMBuilder func(cfg config.ModelConfig) (llm.LLMBackend, error)
}

// DoctorOutcome carries the overall result so the CLI can choose its exit code.
type DoctorOutcome struct {
	Failed bool
}

// RunDoctor renders the diagnostics report to stdout. Per-check failures are
// report lines, not errors; the outcome reports whether any hard check failed.
func RunDoctor(ctx context.Context, opts DoctorOptions, stdout, _ io.Writer) (DoctorOutcome, error) {
	lookup := opts.LookupEnv
	if lookup == nil {
		lookup = os.LookupEnv
	}

	configPath := opts.ConfigPath
	if configPath == "" {
		configPath = paths.Default().ConfigFile
	}

	environment := ui.Section{
		Title: i18n.T("doctor.section.environment"),
		Checks: []ui.Check{
			{Status: ui.CheckOK, Label: i18n.T("doctor.check.version"), Detail: version.Version},
			{Status: ui.CheckOK, Label: i18n.T("doctor.check.platform"), Detail: platform.Summary()},
		},
	}

	configSection := ui.Section{Title: i18n.T("doctor.section.config")}
	cfg, configErr := config.Load(configPath)
	switch {
	case configErr != nil:
		// Load returns defaults+nil for a missing file, so an error means the
		// file exists but is unparsable; keep checking the rest on defaults.
		cfg = config.Default()
		configSection.Checks = append(configSection.Checks, ui.Check{
			Status: ui.CheckFail,
			Label:  i18n.T("doctor.check.config_file"),
			Detail: i18n.T("doctor.detail.config_invalid", redact.Text(apperrors.Brief(configErr))),
			Hint:   i18n.T("doctor.hint.config"),
		})
	default:
		if _, err := os.Stat(configPath); err != nil {
			configSection.Checks = append(configSection.Checks, ui.Check{
				Status: ui.CheckWarn,
				Label:  i18n.T("doctor.check.config_file"),
				Detail: i18n.T("doctor.detail.config_defaults", configPath),
				Hint:   i18n.T("doctor.hint.config"),
			})
		} else {
			configSection.Checks = append(configSection.Checks, ui.Check{
				Status: ui.CheckOK,
				Label:  i18n.T("doctor.check.config_file"),
				Detail: configPath,
			})
		}
	}
	classifierModel := config.ClassifierModel(cfg)
	configSection.Checks = append(configSection.Checks, ui.Check{
		Status: ui.CheckOK,
		Label:  i18n.T("doctor.check.classifier_model"),
		Detail: i18n.T("doctor.detail.classifier_model", classifierModel.Provider, classifierModel.Model),
	})
	configSection.Checks = append(configSection.Checks, apiKeyCheck(cfg, lookup))

	connectivity := ui.Section{Title: i18n.T("doctor.section.connectivity")}
	if opts.Offline {
		connectivity.Checks = append(connectivity.Checks,
			ui.Check{Status: ui.CheckSkip, Label: i18n.T("doctor.check.llm_probe"), Detail: i18n.T("doctor.detail.offline")},
			ui.Check{Status: ui.CheckSkip, Label: i18n.T("doctor.check.classifier_probe"), Detail: i18n.T("doctor.detail.offline")},
		)
	} else {
		builder := opts.LLMBuilder
		if builder == nil {
			builder = func(c config.ModelConfig) (llm.LLMBackend, error) {
				return llm.CreateLLMBackend(c, llm.RegistryOptions{Env: llm.OSEnv()})
			}
		}
		proposal := make(chan ui.Check, 1)
		go func() { proposal <- probeCheck(ctx, i18n.T("doctor.check.llm_probe"), builder, cfg.LLM) }()
		review := probeCheck(ctx, i18n.T("doctor.check.classifier_probe"), builder, classifierModel)
		connectivity.Checks = append(connectivity.Checks, <-proposal, review)
	}

	engine := safety.NewNativeSafetyEngine()
	safetySection := ui.Section{
		Title: i18n.T("doctor.section.safety"),
		Checks: []ui.Check{
			{Status: ui.CheckOK, Label: i18n.T("doctor.check.safety_engine"), Detail: engine.Name()},
			{Status: ui.CheckOK, Label: i18n.T("doctor.check.native_mandatory"), Detail: i18n.T("doctor.detail.native_mandatory")},
			{Status: ui.CheckOK, Label: i18n.T("doctor.check.native_rules"), Detail: i18n.T("doctor.detail.rule_count", engine.RuleCount())},
		},
	}
	if smoke, err := engine.CheckCommand(ctx, "git status"); err != nil {
		safetySection.Checks = append(safetySection.Checks, ui.Check{
			Status: ui.CheckFail,
			Label:  i18n.T("doctor.check.native_smoke"),
			Detail: i18n.T("doctor.detail.smoke", redact.Text(err.Error())),
		})
	} else {
		safetySection.Checks = append(safetySection.Checks, ui.Check{
			Status: ui.CheckOK,
			Label:  i18n.T("doctor.check.native_smoke"),
			Detail: i18n.T("doctor.detail.smoke", string(smoke.Verdict)),
		})
	}

	if opts.HistoryPath != "" {
		cfg.History.Path = opts.HistoryPath
	}
	storage := ui.Section{
		Title:  i18n.T("doctor.section.storage"),
		Checks: []ui.Check{historyFileCheck(cfg.History.Path)},
	}
	if err := probeHistoryWritable(cfg.History.Path); err != nil {
		storage.Checks = append(storage.Checks, ui.Check{
			Status: ui.CheckFail,
			Label:  i18n.T("doctor.check.history_writable"),
			Detail: i18n.T("doctor.detail.unwritable", err.Error()),
			Hint:   i18n.T("doctor.hint.history"),
		})
	} else {
		storage.Checks = append(storage.Checks, ui.Check{
			Status: ui.CheckOK,
			Label:  i18n.T("doctor.check.history_writable"),
			Detail: i18n.T("doctor.detail.writable"),
		})
	}

	sections := []ui.Section{environment, configSection, connectivity, safetySection, storage}
	fmt.Fprintln(stdout, ui.RenderReport(sections, opts.Styled))
	return DoctorOutcome{Failed: ui.ReportHasFailure(sections)}, nil
}

func apiKeyCheck(cfg config.Config, lookup func(string) (string, bool)) ui.Check {
	label := i18n.T("doctor.check.api_key")
	switch {
	case cfg.LLM.APIKey != nil && *cfg.LLM.APIKey != "":
		return ui.Check{Status: ui.CheckOK, Label: label, Detail: i18n.T("doctor.detail.api_key_inline")}
	case cfg.LLM.APIKeyEnv != nil && *cfg.LLM.APIKeyEnv != "":
		envName := *cfg.LLM.APIKeyEnv
		if v, ok := lookup(envName); ok && v != "" {
			return ui.Check{Status: ui.CheckOK, Label: label, Detail: i18n.T("doctor.detail.api_key_present", envName)}
		}
		return ui.Check{
			Status: ui.CheckFail,
			Label:  label,
			Detail: i18n.T("doctor.detail.api_key_missing", envName),
			Hint:   i18n.T("doctor.hint.api_key", envName),
		}
	default:
		return ui.Check{
			Status: ui.CheckFail,
			Label:  label,
			Detail: i18n.T("doctor.detail.api_key_none"),
			Hint:   i18n.T("doctor.hint.api_key", "OPENROUTER_API_KEY"),
		}
	}
}

func probeCheck(ctx context.Context, label string, builder func(config.ModelConfig) (llm.LLMBackend, error), model config.ModelConfig) ui.Check {
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	backend, err := builder(model)
	if err != nil {
		return failedProbe(label, err.Error())
	}
	res, err := backend.ValidateConfig(probeCtx, model)
	switch {
	case err != nil:
		return failedProbe(label, err.Error())
	case res.OK:
		return ui.Check{Status: ui.CheckOK, Label: label, Detail: redact.Text(res.Message)}
	default:
		return failedProbe(label, res.Message)
	}
}

func failedProbe(label, message string) ui.Check {
	return ui.Check{
		Status: ui.CheckFail,
		Label:  label,
		Detail: i18n.T("doctor.detail.probe_failed", redact.Text(message)),
		Hint:   i18n.T("doctor.hint.llm"),
	}
}

func historyFileCheck(path string) ui.Check {
	check := ui.Check{Status: ui.CheckOK, Label: i18n.T("doctor.check.history_path"), Detail: path}
	report, err := history.ScanNewest(path, func(history.Entry) bool { return true })
	switch {
	case err != nil:
		check.Status = ui.CheckFail
		check.Hint = i18n.T("doctor.hint.history_unreadable", redact.Text(err.Error()))
	case report.Skipped > 0:
		check.Status = ui.CheckWarn
		check.Hint = i18n.T("history.warning.skipped", report.Skipped, report.FirstInvalidLine, report.FirstInvalidFile)
	}
	return check
}

func probeHistoryWritable(historyPath string) error {
	dir := filepath.Dir(historyPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	probe, err := os.CreateTemp(dir, ".neoask-write-test-*")
	if err != nil {
		return err
	}
	defer os.Remove(probe.Name())
	if _, err := probe.WriteString("ok"); err != nil {
		_ = probe.Close()
		return err
	}
	return probe.Close()
}
