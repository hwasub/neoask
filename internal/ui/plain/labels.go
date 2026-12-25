package plain

import (
	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/safety"
)

func RiskLabel(risk classifier.RiskLevel) string { return i18n.T("ui.shared.risk." + string(risk)) }

func AuthorizationLabel(authorization classifier.Authorization) string {
	return i18n.T("ui.shared.authorization." + string(authorization))
}

func OutcomeLabel(outcome classifier.Outcome) string {
	return i18n.T("ui.shared.outcome." + string(outcome))
}

func VerdictLabel[T classifier.Verdict | safety.SafetyVerdict](verdict T) string {
	return i18n.T("ui.shared.verdict.label." + string(verdict))
}
