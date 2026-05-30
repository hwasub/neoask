// Package safety provides command safety checking primitives.
package safety

import "context"

// SafetyVerdict is one of allow|warn|block|error.
type SafetyVerdict string

const (
	VerdictAllow SafetyVerdict = "allow"
	VerdictWarn  SafetyVerdict = "warn"
	VerdictBlock SafetyVerdict = "block"
	VerdictError SafetyVerdict = "error"
)

// SafetySeverity is one of info|low|medium|high|critical.
type SafetySeverity string

const (
	SeverityInfo     SafetySeverity = "info"
	SeverityLow      SafetySeverity = "low"
	SeverityMedium   SafetySeverity = "medium"
	SeverityHigh     SafetySeverity = "high"
	SeverityCritical SafetySeverity = "critical"
)

// SafetyFinding is a single rule hit.
//
// All four required fields are non-empty in valid output.
type SafetyFinding struct {
	RuleID      string         `json:"ruleId"`
	Severity    SafetySeverity `json:"severity"`
	Title       string         `json:"title"`
	Message     string         `json:"message"`
	Remediation string         `json:"remediation,omitempty"`
}

// SafetyCheckResult is the on-the-wire shape produced by the native engine.
type SafetyCheckResult struct {
	Verdict  SafetyVerdict   `json:"verdict"`
	Findings []SafetyFinding `json:"findings"`
	Source   string          `json:"source"`
}

// SafetyEngine is the contract every checker satisfies.
type SafetyEngine interface {
	Name() string
	IsAvailable(ctx context.Context) (bool, error)
	CheckCommand(ctx context.Context, command string) (SafetyCheckResult, error)
}
