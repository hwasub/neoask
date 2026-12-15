package ask

type DecisionType string

const (
	DecisionRun                 DecisionType = "run"
	DecisionEdit                DecisionType = "edit"
	DecisionFollowUp            DecisionType = "follow_up"
	DecisionSaferAlternative    DecisionType = "safer_alternative"
	DecisionRunAlternative      DecisionType = "run_alternative"
	DecisionBack                DecisionType = "back"
	DecisionRetryClassification DecisionType = "retry_classification"
	DecisionCancel              DecisionType = "cancel"
)

// Decision is the user's reply to a prompt. Index is meaningful only when
// Type == DecisionRunAlternative; it indexes into proposal.Alternatives.
type Decision struct {
	Type  DecisionType
	Index int
}

type DecisionContext struct {
	CanGoBack     bool
	FollowUpNotes []FollowUpNote
}
