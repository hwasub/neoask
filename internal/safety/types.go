// Package safety provides command safety checking primitives.
//
// Two engines exist: the external `tirith` checker (the primary), and an
// embedded conservative regex-based "fallback" engine. They can be composed by
// the registry so that a `block` from either side is honored, and a `warn`
// from the fallback is preserved when tirith allows.
package safety

import (
	"context"
	"encoding/json"
)

// SafetyVerdict mirrors the TS enum exactly: allow|warn|block|error.
type SafetyVerdict string

const (
	VerdictAllow SafetyVerdict = "allow"
	VerdictWarn  SafetyVerdict = "warn"
	VerdictBlock SafetyVerdict = "block"
	VerdictError SafetyVerdict = "error"
)

// SafetySeverity mirrors the TS enum: info|low|medium|high|critical.
type SafetySeverity string

const (
	SeverityInfo     SafetySeverity = "info"
	SeverityLow      SafetySeverity = "low"
	SeverityMedium   SafetySeverity = "medium"
	SeverityHigh     SafetySeverity = "high"
	SeverityCritical SafetySeverity = "critical"
)

// SafetyFinding is a single rule hit (or tirith finding).
//
// All four required fields are non-empty in valid output.
type SafetyFinding struct {
	RuleID      string         `json:"ruleId"`
	Severity    SafetySeverity `json:"severity"`
	Title       string         `json:"title"`
	Message     string         `json:"message"`
	Remediation string         `json:"remediation,omitempty"`
}

// SafetyCheckResult is the on-the-wire shape produced by both engines.
//
// `Raw` holds the original tirith JSON output (or any provider-specific blob)
// when present. It is `json.RawMessage` so we never lose precision; redaction
// passes treat it as opaque text.
type SafetyCheckResult struct {
	Verdict      SafetyVerdict      `json:"verdict"`
	Findings     []SafetyFinding    `json:"findings"`
	Source       string             `json:"source"`
	Raw          json.RawMessage    `json:"raw,omitempty"`
	FallbackUsed bool               `json:"fallbackUsed,omitempty"`
	PrimaryError *SafetyCheckResult `json:"primaryError,omitempty"`
	Suggestion   string             `json:"suggestion,omitempty"`
}

// SafetyEngine is the contract every checker satisfies.
type SafetyEngine interface {
	Name() string
	IsAvailable(ctx context.Context) (bool, error)
	CheckCommand(ctx context.Context, command string) (SafetyCheckResult, error)
}
