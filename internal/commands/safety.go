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
func RunSafetyCheck(ctx context.Context, opts SafetyOptions, command string, stdout, stderr io.Writer) (SafetyCheckOutcome, error) {
	if strings.TrimSpace(command) == "" {
		e := apperrors.Safety("safety.error.empty_command")
		fmt.Fprintln(stderr, e.Error())
		return SafetyCheckOutcome{}, e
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
		fmt.Fprintln(stderr, redact.Text(err.Error()))
		return SafetyCheckOutcome{Verdict: safety.VerdictError}, err
	}
	fmt.Fprintln(stdout, plain.RenderSafety(result))
	return SafetyCheckOutcome{Verdict: result.Verdict}, nil
}
