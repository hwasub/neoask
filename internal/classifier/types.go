package classifier

import (
	"context"

	"github.com/hwasub/neoask/internal/safety"
)

type RiskLevel string

const (
	RiskLow      RiskLevel = "low"
	RiskMedium   RiskLevel = "medium"
	RiskHigh     RiskLevel = "high"
	RiskCritical RiskLevel = "critical"
)

type Authorization string

const (
	AuthorizationUnknown Authorization = "unknown"
	AuthorizationLow     Authorization = "low"
	AuthorizationMedium  Authorization = "medium"
	AuthorizationHigh    Authorization = "high"
)

type Outcome string

const (
	OutcomeAllow Outcome = "allow"
	OutcomeDeny  Outcome = "deny"
)

type Verdict string

const (
	VerdictAllow Verdict = "allow"
	VerdictWarn  Verdict = "warn"
	VerdictBlock Verdict = "block"
	VerdictError Verdict = "error"
)

type EvidenceSource string

const (
	EvidencePrompt           EvidenceSource = "prompt"
	EvidenceClarification    EvidenceSource = "clarification"
	EvidencePlaceholder      EvidenceSource = "placeholder"
	EvidenceEdit             EvidenceSource = "edit"
	EvidenceAlternative      EvidenceSource = "alternative"
	EvidenceFollowUp         EvidenceSource = "follow_up"
	EvidenceSaferAlternative EvidenceSource = "safer_alternative"
)

type UserEvidence struct {
	Source  EvidenceSource `json:"source"`
	Content string         `json:"content"`
}

type Action struct {
	Command       string   `json:"command"`
	ExecutionMode string   `json:"executionMode"`
	Program       string   `json:"program,omitempty"`
	Args          []string `json:"args,omitempty"`
	CWD           string   `json:"cwd"`
	OS            string   `json:"os"`
	Shell         string   `json:"shell"`
}

type ReviewInput struct {
	UserEvidence []UserEvidence `json:"userEvidence"`
	Action       Action         `json:"action"`
}

type Assessment struct {
	RiskLevel     RiskLevel     `json:"riskLevel"`
	Authorization Authorization `json:"userAuthorization"`
	Outcome       Outcome       `json:"outcome"`
	Rationale     string        `json:"rationale"`
}

type PolicyFinding struct {
	Code string `json:"code"`
}

type Result struct {
	Native         safety.SafetyCheckResult `json:"native"`
	NativeError    string                   `json:"nativeError,omitempty"`
	LLM            *Assessment              `json:"llm,omitempty"`
	LLMError       string                   `json:"llmError,omitempty"`
	Verdict        Verdict                  `json:"verdict"`
	PolicyFindings []PolicyFinding          `json:"policyFindings,omitempty"`
	ActionKey      string                   `json:"actionKey"`
	PolicyVersion  string                   `json:"policyVersion"`
}

type LLMReviewer interface {
	ReviewCommand(context.Context, ReviewInput) (Assessment, error)
}

type CommandClassifier interface {
	ClassifyCommand(context.Context, ReviewInput) Result
}
