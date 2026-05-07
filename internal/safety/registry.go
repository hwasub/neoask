package safety

import (
	"context"

	"github.com/sheeki03/neoask/internal/config"
	"github.com/sheeki03/neoask/internal/i18n"
)

// SafetyRegistryOptions wires test fakes / overrides into `CreateSafetyEngine`.
type SafetyRegistryOptions struct {
	Tirith   *TirithSafetyEngineOptions
	Fallback SafetyEngine
}

// CreateSafetyEngine returns the policy-composed engine for the given config.
// If `cfg.Engine == "fallback"`, the bare fallback engine is returned. Otherwise
// a `PolicySafetyEngine` wrapping tirith + fallback (gated by
// `cfg.FallbackEnabled`) is returned.
func CreateSafetyEngine(cfg config.SafetyConfig, opts SafetyRegistryOptions) SafetyEngine {
	var fallback SafetyEngine = opts.Fallback
	if fallback == nil {
		fallback = NewFallbackSafetyEngine()
	}
	if cfg.Engine == "fallback" {
		return fallback
	}
	tirithOpts := TirithSafetyEngineOptions{
		TirithPath: cfg.TirithPath,
		TimeoutMs:  cfg.CheckTimeoutMs,
	}
	if opts.Tirith != nil {
		merged := *opts.Tirith
		if merged.TirithPath == "" {
			merged.TirithPath = tirithOpts.TirithPath
		}
		if merged.TimeoutMs == 0 {
			merged.TimeoutMs = tirithOpts.TimeoutMs
		}
		tirithOpts = merged
	}
	tirith := NewTirithSafetyEngine(tirithOpts)
	return &PolicySafetyEngine{
		primary:         tirith,
		fallback:        fallback,
		fallbackEnabled: cfg.FallbackEnabled,
	}
}

// ApplySafetyDecision merges `primary` and `fallback` per the table in
// GO_REWRITE_PLAN.md §S2 (rows R1..R9). The behavior matches the TS
// `applySafetyDecision` function exactly.
func ApplySafetyDecision(primary SafetyCheckResult, fallback *SafetyCheckResult) SafetyCheckResult {
	if primary.Verdict == VerdictBlock {
		return primary
	}
	if fallback == nil {
		return primary
	}

	if primary.Verdict != VerdictError {
		if fallback.Verdict == VerdictBlock {
			out := *fallback
			out.FallbackUsed = true
			out.Suggestion = i18n.T("safety.registry.suggestion.fallback_blocked")
			return out
		}
		if primary.Verdict == VerdictAllow && fallback.Verdict == VerdictWarn {
			out := *fallback
			out.FallbackUsed = true
			out.Suggestion = i18n.T("safety.registry.suggestion.fallback_warned")
			return out
		}
		return primary
	}

	primaryCopy := primary
	if fallback.Verdict == VerdictBlock || fallback.Verdict == VerdictWarn {
		out := *fallback
		out.FallbackUsed = true
		out.PrimaryError = &primaryCopy
		out.Suggestion = i18n.T("safety.registry.suggestion.run_install")
		return out
	}

	if fallback.Verdict == VerdictAllow {
		return SafetyCheckResult{
			Verdict:      VerdictWarn,
			Source:       "fallback",
			FallbackUsed: true,
			PrimaryError: &primaryCopy,
			Suggestion:   i18n.T("safety.registry.suggestion.run_install"),
			Findings: []SafetyFinding{
				{
					RuleID:   "primary_checker_unavailable",
					Severity: SeverityLow,
					Title:    i18n.T("safety.registry.primary_checker_unavailable.title"),
					Message:  i18n.T("safety.registry.primary_checker_unavailable.message"),
				},
			},
		}
	}

	// Both engines returned error.
	combined := []SafetyFinding{}
	combined = append(combined, primary.Findings...)
	combined = append(combined, SafetyFinding{
		RuleID:   "both_engines_failed",
		Severity: SeverityMedium,
		Title:    i18n.T("safety.registry.both_engines_failed.title"),
		Message:  i18n.T("safety.registry.both_engines_failed.message"),
	})
	combined = append(combined, fallback.Findings...)
	return SafetyCheckResult{
		Verdict:      VerdictError,
		Source:       "tirith",
		FallbackUsed: true,
		PrimaryError: &primaryCopy,
		Suggestion:   i18n.T("safety.registry.suggestion.run_status"),
		Findings:     combined,
	}
}

// PolicySafetyEngine chains a primary engine (typically tirith) with a fallback
// (typically the embedded regex engine), running both and merging verdicts via
// `ApplySafetyDecision`. When `fallbackEnabled` is false, only the primary
// runs.
type PolicySafetyEngine struct {
	primary         SafetyEngine
	fallback        SafetyEngine
	fallbackEnabled bool
}

// NewPolicySafetyEngine is exposed primarily for tests; production callers
// should go through `CreateSafetyEngine`.
func NewPolicySafetyEngine(primary, fallback SafetyEngine, fallbackEnabled bool) *PolicySafetyEngine {
	return &PolicySafetyEngine{primary: primary, fallback: fallback, fallbackEnabled: fallbackEnabled}
}

// Name identifies this composite engine.
func (e *PolicySafetyEngine) Name() string { return "tirith-with-fallback" }

// IsAvailable reports the primary engine's availability.
func (e *PolicySafetyEngine) IsAvailable(ctx context.Context) (bool, error) {
	return e.primary.IsAvailable(ctx)
}

// CheckCommand runs primary first, then fallback (when enabled), then merges.
// A panic from the fallback is converted into an error result with a
// `fallback_error` finding, matching the TS try/catch semantics.
func (e *PolicySafetyEngine) CheckCommand(ctx context.Context, command string) (SafetyCheckResult, error) {
	primaryResult, err := e.primary.CheckCommand(ctx, command)
	if err != nil {
		primaryResult = SafetyCheckResult{
			Verdict: VerdictError,
			Source:  "tirith",
			Findings: []SafetyFinding{
				{
					RuleID:   "tirith_error",
					Severity: SeverityMedium,
					Title:    i18n.T("safety.tirith.error.title"),
					Message:  err.Error(),
				},
			},
		}
	}
	if !e.fallbackEnabled {
		return primaryResult, nil
	}

	fallbackResult, fbErr := callFallbackSafely(ctx, e.fallback, command)
	if fbErr != nil {
		fallbackResult = SafetyCheckResult{
			Verdict: VerdictError,
			Source:  "fallback",
			Findings: []SafetyFinding{
				{
					RuleID:   "fallback_error",
					Severity: SeverityMedium,
					Title:    i18n.T("safety.registry.fallback_error.title"),
					Message:  fbErr.Error(),
				},
			},
		}
	}
	return ApplySafetyDecision(primaryResult, &fallbackResult), nil
}

// callFallbackSafely runs the fallback with a recover() wrapper so that a
// panic surfaces as a typed error instead of crashing the process.
func callFallbackSafely(ctx context.Context, engine SafetyEngine, command string) (result SafetyCheckResult, err error) {
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(error); ok {
				err = e
			} else {
				err = newRuntimeError(r)
			}
		}
	}()
	return engine.CheckCommand(ctx, command)
}

type runtimeError struct{ value any }

func (e runtimeError) Error() string {
	if e.value == nil {
		return "fallback panicked"
	}
	return formatPanic(e.value)
}

func newRuntimeError(v any) error { return runtimeError{value: v} }

func formatPanic(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	if e, ok := v.(error); ok {
		return e.Error()
	}
	return "fallback panicked"
}
