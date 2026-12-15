package ask

import (
	"context"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/executor"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/redact"
)

type ExecutionFailure struct {
	Result     *executor.ExecutionResult
	StartError string
}

// PromptIO is the human-input contract for the ask state machine.
//
// Implementations live under internal/ui/plain (S4) and internal/ui/rich (S5).
// The state machine never imports either — it only sees this interface.
type PromptIO interface {
	// Decision asks the user what to do given a combined classification.
	Decision(ctx context.Context, result *classifier.Result, proposal *llm.CommandProposal, options DecisionContext) (Decision, error)

	ConfirmHighRisk(ctx context.Context, result *classifier.Result, proposal *llm.CommandProposal, challenge ConfirmationChallenge) (ConfirmationResult, error)
	SelectSecretDisclosure(ctx context.Context, request SecretDisclosureRequest) (SecretDisclosureSelection, error)
	ConfirmSecretDisclosure(ctx context.Context, request SecretDisclosureRequest, selected []redact.Finding, challenge ConfirmationChallenge) (ConfirmationResult, error)

	ExecutionFailure(ctx context.Context, failure ExecutionFailure, proposal *llm.CommandProposal) (Decision, error)

	// PlaceholderDecision is invoked before classification when the proposal
	// has unresolved placeholder tokens.
	PlaceholderDecision(ctx context.Context, proposal *llm.CommandProposal) (Decision, error)

	// Edit asks for an edited command. Returns the new command string.
	Edit(ctx context.Context, current string) (string, error)

	// Clarification is invoked when the model returned requiresClarification=true.
	Clarification(ctx context.Context, question string, options []llm.ClarificationOption) (string, error)

	// PlaceholderValues collects values for each placeholder. The returned
	// map keys are placeholder names (UPPERCASE). A nil map goes back.
	PlaceholderValues(ctx context.Context, placeholders []llm.CommandPlaceholder) (map[string]string, error)

	// FollowUp collects a free-form follow-up question. An empty reply goes back.
	FollowUp(ctx context.Context) (string, error)
}
