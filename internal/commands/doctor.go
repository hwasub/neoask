// Package commands holds the bodies of every neoask subcommand. The Cobra
// wiring in internal/cli is kept thin: it parses flags and calls the Run* entry
// points here. Side-effects (printing, exit codes) flow through io.Writers
// passed in by the caller so the commands stay testable.
package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/sheeki03/neoask/internal/config"
	apperrors "github.com/sheeki03/neoask/internal/errors"
	"github.com/sheeki03/neoask/internal/i18n"
	"github.com/sheeki03/neoask/internal/llm"
	"github.com/sheeki03/neoask/internal/paths"
	"github.com/sheeki03/neoask/internal/platform"
	"github.com/sheeki03/neoask/internal/redact"
	"github.com/sheeki03/neoask/internal/safety"
	"github.com/sheeki03/neoask/internal/version"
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
	} else {
		if _, err := os.Stat(configPath); err != nil {
			lines = append(lines, i18n.T("doctor.line.config_missing", configPath))
		} else {
			lines = append(lines, i18n.T("doctor.line.config_path", configPath))
		}
	}
	lines = append(lines, i18n.T("doctor.line.history_path", cfg.History.Path))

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
		}
	default:
		lines = append(lines, i18n.T("doctor.line.api_key_missing", "(no env name configured)"))
	}

	// LLM connectivity probe
	if opts.Offline {
		lines = append(lines, i18n.T("doctor.line.llm_skipped"))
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
		} else {
			res, err := backend.ValidateConfig(probeCtx, cfg.LLM)
			switch {
			case err != nil:
				lines = append(lines, i18n.T("doctor.line.llm_failed", redact.Text(err.Error())))
			case res.OK:
				lines = append(lines, i18n.T("doctor.line.llm_ok", res.Message))
			default:
				lines = append(lines, i18n.T("doctor.line.llm_failed", redact.Text(res.Message)))
			}
		}
		cancel()
	}

	// Safety engine status
	lines = append(lines, i18n.T("doctor.line.safety_engine", cfg.Safety.Engine))
	tirith, _ := safety.FindTirithExecutable(cfg.Safety.TirithPath, nil)
	if tirith == "" {
		lines = append(lines, i18n.T("doctor.line.tirith_missing"))
	} else {
		ver := safety.ProbeTirithVersion(ctx, tirith, nil, 1000)
		lines = append(lines, i18n.T("doctor.line.tirith_found", tirith, ver))
	}

	// tirith metadata
	if md, ok := readTirithMetadata(); ok {
		lines = append(lines, i18n.T("doctor.line.tirith_metadata", md["version"], md["sha256"]))
	} else {
		lines = append(lines, i18n.T("doctor.line.tirith_metadata_unavailable"))
	}

	// Fallback smoke
	fallback := safety.NewFallbackSafetyEngine()
	smoke, err := fallback.CheckCommand(ctx, "git status")
	if err != nil {
		lines = append(lines, i18n.T("doctor.line.fallback_smoke", err.Error()))
	} else {
		lines = append(lines, i18n.T("doctor.line.fallback_smoke", string(smoke.Verdict)))
	}

	// History dir writability probe
	if err := probeHistoryWritable(cfg.History.Path); err != nil {
		lines = append(lines, i18n.T("doctor.line.history_unwritable", err.Error()))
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

func readTirithMetadata() (map[string]string, bool) {
	p := paths.Default().TirithMetadataFile
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, false
	}
	var out map[string]string
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, false
	}
	return out, true
}
