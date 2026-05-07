package commands

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/sheeki03/neoask/internal/config"
	apperrors "github.com/sheeki03/neoask/internal/errors"
	"github.com/sheeki03/neoask/internal/i18n"
	"github.com/sheeki03/neoask/internal/redact"
	"github.com/sheeki03/neoask/internal/safety"
	"github.com/sheeki03/neoask/internal/ui/plain"
)

// SafetyOptions controls the safety subcommands.
type SafetyOptions struct {
	ConfigPath string
	// EngineFactory allows tests to inject a fake SafetyEngine.
	EngineFactory func(cfg config.SafetyConfig) safety.SafetyEngine
	// InstallFn / UpdateFn allow tests to skip the network in install / update.
	InstallFn func(opts safety.TirithInstallOptions) (safety.TirithInstallResult, error)
	UpdateFn  func(opts safety.TirithInstallOptions) (safety.TirithInstallResult, error)
	DryRun    bool
}

// RunSafetyStatus prints engine state, tirith path/version, fallback rule count.
func RunSafetyStatus(ctx context.Context, opts SafetyOptions, stdout, stderr io.Writer) error {
	cfg, err := config.Load(configPathOr(opts.ConfigPath))
	if err != nil {
		fmt.Fprintln(stderr, redact.Text(apperrors.FormatUserFacing(err)))
		return err
	}
	fmt.Fprintln(stdout, i18n.T("safety.status.engine", cfg.Safety.Engine))

	tirithPath, _ := safety.FindTirithExecutable(cfg.Safety.TirithPath, nil)
	if tirithPath == "" {
		fmt.Fprintln(stdout, i18n.T("safety.status.path_missing"))
	} else {
		fmt.Fprintln(stdout, i18n.T("safety.status.path_found", tirithPath))
		ver := safety.ProbeTirithVersion(ctx, tirithPath, nil, 1000)
		fmt.Fprintln(stdout, i18n.T("safety.status.version", ver))
	}
	if md, ok := readTirithMetadata(); ok {
		fmt.Fprintln(stdout, i18n.T("safety.status.tirith_metadata",
			md["version"], md["sha256"], md["installedAt"]))
	} else {
		fmt.Fprintln(stdout, i18n.T("safety.status.tirith_metadata_missing"))
	}

	if cfg.Safety.FallbackEnabled {
		fmt.Fprintln(stdout, i18n.T("safety.status.fallback_enabled"))
	} else {
		fmt.Fprintln(stdout, i18n.T("safety.status.fallback_disabled"))
	}
	fmt.Fprintln(stdout, i18n.T("safety.status.fallback_rule_count",
		safety.NewFallbackSafetyEngine().RuleCount()))
	return nil
}

// RunSafetyCheck runs the safety engine against a literal command. Returns a
// non-nil "block" sentinel error so the caller can map verdict block → exit 1.
type SafetyCheckOutcome struct {
	Verdict safety.SafetyVerdict
}

// RunSafetyCheck runs the configured safety engine on the literal command and
// returns the verdict. Calling code decides exit codes from `outcome.Verdict`.
func RunSafetyCheck(ctx context.Context, opts SafetyOptions, command string, stdout, stderr io.Writer) (SafetyCheckOutcome, error) {
	if strings.TrimSpace(command) == "" {
		e := apperrors.Safety("safety.error.empty_command")
		fmt.Fprintln(stderr, e.Error())
		return SafetyCheckOutcome{}, e
	}
	cfg, err := config.Load(configPathOr(opts.ConfigPath))
	if err != nil {
		fmt.Fprintln(stderr, redact.Text(apperrors.FormatUserFacing(err)))
		return SafetyCheckOutcome{}, err
	}
	factory := opts.EngineFactory
	if factory == nil {
		factory = func(c config.SafetyConfig) safety.SafetyEngine {
			return safety.CreateSafetyEngine(c, safety.SafetyRegistryOptions{})
		}
	}
	engine := factory(cfg.Safety)
	result, err := engine.CheckCommand(ctx, command)
	if err != nil {
		fmt.Fprintln(stderr, redact.Text(err.Error()))
		return SafetyCheckOutcome{Verdict: safety.VerdictError}, err
	}
	fmt.Fprintln(stdout, plain.RenderSafety(result))
	return SafetyCheckOutcome{Verdict: result.Verdict}, nil
}

// RunSafetyInstall runs the install workflow, optionally as a dry-run.
func RunSafetyInstall(ctx context.Context, opts SafetyOptions, stdout, stderr io.Writer) error {
	if opts.DryRun {
		fmt.Fprintln(stdout, i18n.T("safety.install.dry_run", safety.TirithLatestReleaseURL))
		return nil
	}
	fn := opts.InstallFn
	if fn == nil {
		fn = safety.InstallTirithBinary
	}
	res, err := fn(safety.TirithInstallOptions{})
	if err != nil {
		fmt.Fprintln(stderr, redact.Text(err.Error()))
		return err
	}
	fmt.Fprintln(stdout, i18n.T("safety.install.installed", res.Version))
	fmt.Fprintln(stdout, i18n.T("safety.install.path", res.Path))
	fmt.Fprintln(stdout, i18n.T("safety.install.asset", res.AssetName))
	fmt.Fprintln(stdout, i18n.T("safety.install.sha256", res.SHA256))
	_ = ctx
	return nil
}

// RunSafetyUpdate runs the update workflow.
func RunSafetyUpdate(ctx context.Context, opts SafetyOptions, stdout, stderr io.Writer) error {
	if opts.DryRun {
		fmt.Fprintln(stdout, i18n.T("safety.install.dry_run", safety.TirithLatestReleaseURL))
		return nil
	}
	fn := opts.UpdateFn
	if fn == nil {
		fn = safety.UpdateTirithBinary
	}
	res, err := fn(safety.TirithInstallOptions{})
	if err != nil {
		fmt.Fprintln(stderr, redact.Text(err.Error()))
		return err
	}
	fmt.Fprintln(stdout, i18n.T("safety.install.updated", res.Version))
	fmt.Fprintln(stdout, i18n.T("safety.install.path", res.Path))
	fmt.Fprintln(stdout, i18n.T("safety.install.asset", res.AssetName))
	fmt.Fprintln(stdout, i18n.T("safety.install.sha256", res.SHA256))
	_ = ctx
	return nil
}

// RunSafetyPath prints the resolved tirith binary path or "not installed".
func RunSafetyPath(opts SafetyOptions, stdout, stderr io.Writer) error {
	cfg, err := config.Load(configPathOr(opts.ConfigPath))
	if err != nil {
		fmt.Fprintln(stderr, redact.Text(apperrors.FormatUserFacing(err)))
		return err
	}
	tirithPath, _ := safety.FindTirithExecutable(cfg.Safety.TirithPath, nil)
	if tirithPath == "" {
		fmt.Fprintln(stdout, i18n.T("safety.status.path_missing"))
		return nil
	}
	fmt.Fprintln(stdout, tirithPath)
	return nil
}
