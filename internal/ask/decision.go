package ask

// DecisionType mirrors src/ui/prompts.ts DecisionType.
type DecisionType string

const (
	DecisionRun              DecisionType = "run"
	DecisionEdit             DecisionType = "edit"
	DecisionFollowUp         DecisionType = "follow_up"
	DecisionSaferAlternative DecisionType = "safer_alternative"
	DecisionRunAlternative   DecisionType = "run_alternative"
	DecisionRetrySafety      DecisionType = "retry_safety"
	DecisionCancel           DecisionType = "cancel"
)

// Decision mirrors src/ui/prompts.ts Decision.
//
// Index is meaningful only when Type == DecisionRunAlternative; it indexes
// into proposal.Alternatives.
type Decision struct {
	Type  DecisionType
	Index int
}
