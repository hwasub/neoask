package ask

import (
	"context"
	"io"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/config"
	"github.com/hwasub/neoask/internal/executor"
	"github.com/hwasub/neoask/internal/history"
	"github.com/hwasub/neoask/internal/llm"
)

// FollowUpNote is held in the ask package so the state machine doesn't have
// to import internal/ui.
type FollowUpNote struct {
	Question string
	Answer   string
}

type CommandChange struct {
	Kind            string
	PreviousCommand string
}

// Runtime carries everything the state machine needs. Side effects are
// reachable only through the function / interface fields; the state machine
// itself imports nothing from internal/cli or internal/ui.
type Runtime struct {
	Request      string
	Options      AskCliOptions
	Config       config.Config
	ResponseMode llm.ResponseMode
	Cwd          string
	Context      llm.RuntimeContext
	Stdin        llm.StdinContext

	LLM        llm.LLMBackend
	Classifier classifier.CommandClassifier
	// Prefetcher, when set, must be the source Classifier takes its results from.
	Prefetcher *classifier.Prefetcher
	Continue   func(ctx context.Context, input llm.ConversationInput, status string) (llm.LLMResponse, error)

	Output      io.Writer
	ErrorOutput io.Writer

	PromptIO PromptIO

	AppendHistory            func(entry history.Entry) error
	Execute                  func(ctx context.Context, proposal *llm.CommandProposal) (*executor.ExecutionResult, error)
	RefreshContext           func(ctx context.Context) (llm.RuntimeContext, error)
	NewConfirmationChallenge func() (ConfirmationChallenge, error)
	SecretDisclosureGate     *SecretDisclosureGate
	AutoContextEnabled       bool
	probeCount               int
	seenProbes               map[string]struct{}
	ExecuteContextProbe      func(ctx context.Context, request llm.ContextRequest) (*executor.ExecutionResult, error)

	// ProposalRenderer renders a validated proposal before classification.
	// Rich mode uses it for progressive disclosure; plain mode leaves it nil.
	ProposalRenderer func(proposal *llm.CommandProposal, followUpNotes []FollowUpNote, change *CommandChange) string

	// Renderer turns a proposal+safety+followUpNotes triple into the selected
	// UI's static proposal banner. Required.
	Renderer func(proposal *llm.CommandProposal, result *classifier.Result, followUpNotes []FollowUpNote) string

	// AnswerRenderer renders an AnswerResponse for answer-mode runs.
	AnswerRenderer func(answer *llm.AnswerResponse) string

	ExecutionRenderer func(result *executor.ExecutionResult) string
}
