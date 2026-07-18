package commands

import (
	"context"
	"fmt"
	"io"
	"strings"

	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/redact"
	"github.com/hwasub/neoask/internal/safety"
	"github.com/hwasub/neoask/internal/ui/plain"
)

// SafetyOptions controls the safety subcommands.
type SafetyOptions struct {
	EngineFactory func() safety.SafetyEngine
}

// RunSafetyStatus prints the native safety engine state.
func RunSafetyStatus(_ context.Context, _ SafetyOptions, stdout, _ io.Writer) error {
	engine := safety.NewNativeSafetyEngine()
	fmt.Fprintln(stdout, i18n.T("safety.status.engine", engine.Name()))
	fmt.Fprintln(stdout, i18n.T("safety.status.native_rule_count", engine.RuleCount()))
	return nil
}

// SafetyCheckOutcome carries the verdict so the CLI can choose its exit code.
type SafetyCheckOutcome struct {
	Verdict safety.SafetyVerdict
}

// RunSafetyCheck runs the configured safety engine against a literal command.
func RunSafetyCheck(ctx context.Context, opts SafetyOptions, command string, stdout, _ io.Writer) (SafetyCheckOutcome, error) {
	if strings.TrimSpace(command) == "" {
		return SafetyCheckOutcome{}, apperrors.Usage("safety.error.empty_command")
	}
	factory := opts.EngineFactory
	if factory == nil {
		factory = func() safety.SafetyEngine {
			return safety.CreateSafetyEngine(safety.SafetyRegistryOptions{})
		}
	}
	engine := factory()
	result, err := engine.CheckCommand(ctx, command)
	if err != nil {
		e := apperrors.Safety("safety.error.check_failed", redact.Text(apperrors.Brief(err))).WithCause(err)
		return SafetyCheckOutcome{Verdict: safety.VerdictError}, e
	}
	fmt.Fprintln(stdout, plain.RenderSafety(result))
	return SafetyCheckOutcome{Verdict: result.Verdict}, nil
}
