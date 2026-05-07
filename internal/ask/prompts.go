package ask

import (
	"context"

	"github.com/sheeki03/neoask/internal/llm"
	"github.com/sheeki03/neoask/internal/safety"
)

// PromptIO is the human-input contract for the ask state machine.
//
// Implementations live under internal/ui/plain (S4) and internal/ui/rich (S5).
// The state machine never imports either — it only sees this interface.
type PromptIO interface {
	// Decision asks the user what to do given a safety result. `safety` may be
	// nil when called from the placeholder-mode flow.
	Decision(ctx context.Context, result *safety.SafetyCheckResult, proposal *llm.CommandProposal) (Decision, error)

	// PlaceholderDecision is invoked before the safety check when the proposal
	// has unresolved placeholder tokens.
	PlaceholderDecision(ctx context.Context, proposal *llm.CommandProposal) (Decision, error)

	// Edit asks for an edited command. Returns the new command string.
	Edit(ctx context.Context, current string) (string, error)

	// Clarification is invoked when the model returned requiresClarification=true.
	Clarification(ctx context.Context, question string, options []llm.ClarificationOption) (string, error)

	// PlaceholderValues collects values for each placeholder. The returned
	// map keys are placeholder names (UPPERCASE).
	PlaceholderValues(ctx context.Context, placeholders []llm.CommandPlaceholder) (map[string]string, error)

	// FollowUp collects a free-form follow-up question.
	FollowUp(ctx context.Context) (string, error)
}
