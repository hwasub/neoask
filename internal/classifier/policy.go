package classifier

import (
	"strings"

	"github.com/hwasub/neoask/internal/safety"
)

const PolicyVersion = "v1"

const (
	findingInvalidAssessment   = "invalid_assessment"
	findingCriticalAllowed     = "critical_risk_allowed"
	findingUnauthorizedAllowed = "insufficient_authorization_allowed"
	findingStaleResult         = "stale_classification_result"
)

func Combine(native safety.SafetyCheckResult, assessment *Assessment, llmErr error, actionKey string) Result {
	result := Result{
		Native:        native,
		LLM:           assessment,
		ActionKey:     actionKey,
		PolicyVersion: PolicyVersion,
	}

	if native.Verdict == safety.VerdictBlock {
		result.Verdict = VerdictBlock
		if llmErr != nil {
			result.LLMError = llmErr.Error()
		}
		return result
	}
	if native.Verdict == safety.VerdictError {
		result.Verdict = VerdictError
		if llmErr != nil {
			result.LLMError = llmErr.Error()
		}
		return result
	}
	if native.Verdict != safety.VerdictAllow && native.Verdict != safety.VerdictWarn {
		result.Verdict = VerdictError
		result.PolicyFindings = append(result.PolicyFindings, PolicyFinding{Code: findingInvalidAssessment})
		return result
	}
	if llmErr != nil || assessment == nil {
		result.Verdict = VerdictError
		if llmErr != nil {
			result.LLMError = llmErr.Error()
		}
		return result
	}
	if !validAssessment(*assessment) {
		result.Verdict = VerdictError
		result.PolicyFindings = append(result.PolicyFindings, PolicyFinding{Code: findingInvalidAssessment})
		return result
	}

	if assessment.Outcome == OutcomeDeny {
		result.Verdict = VerdictBlock
		return result
	}
	switch assessment.RiskLevel {
	case RiskCritical:
		result.Verdict = VerdictBlock
		result.PolicyFindings = append(result.PolicyFindings, PolicyFinding{Code: findingCriticalAllowed})
	case RiskHigh:
		switch assessment.Authorization {
		case AuthorizationMedium, AuthorizationHigh:
			result.Verdict = VerdictWarn
		case AuthorizationUnknown, AuthorizationLow:
			result.Verdict = VerdictBlock
			result.PolicyFindings = append(result.PolicyFindings, PolicyFinding{Code: findingUnauthorizedAllowed})
		}
	case RiskMedium:
		result.Verdict = VerdictWarn
	case RiskLow:
		result.Verdict = VerdictAllow
	}

	if native.Verdict == safety.VerdictWarn && result.Verdict == VerdictAllow {
		result.Verdict = VerdictWarn
	}
	return result
}

func validAssessment(assessment Assessment) bool {
	if strings.TrimSpace(assessment.Rationale) == "" {
		return false
	}
	switch assessment.RiskLevel {
	case RiskLow, RiskMedium, RiskHigh, RiskCritical:
	default:
		return false
	}
	switch assessment.Authorization {
	case AuthorizationUnknown, AuthorizationLow, AuthorizationMedium, AuthorizationHigh:
	default:
		return false
	}
	return assessment.Outcome == OutcomeAllow || assessment.Outcome == OutcomeDeny
}

func (r Result) Matches(input ReviewInput) bool {
	return r.PolicyVersion == PolicyVersion && r.ActionKey == ActionKey(input)
}

func EnforceCurrent(result Result, input ReviewInput) Result {
	if result.Matches(input) {
		return result
	}
	result.Verdict = VerdictError
	result.PolicyFindings = append(result.PolicyFindings, PolicyFinding{Code: findingStaleResult})
	return result
}
