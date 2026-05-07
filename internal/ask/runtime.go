package ask

import (
	"context"
	"io"

	"github.com/sheeki03/neoask/internal/config"
	"github.com/sheeki03/neoask/internal/executor"
	"github.com/sheeki03/neoask/internal/history"
	"github.com/sheeki03/neoask/internal/llm"
	"github.com/sheeki03/neoask/internal/safety"
)

// FollowUpNote mirrors src/ui/followUp.ts FollowUpNote.
//
// Held here so the state machine doesn't have to import internal/ui.
type FollowUpNote struct {
	Question string
	Answer   string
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

	LLM    llm.LLMBackend
	Safety safety.SafetyEngine

	Output      io.Writer
	ErrorOutput io.Writer

	PromptIO PromptIO

	AppendHistory func(entry history.Entry) error
	Execute       func(ctx context.Context, proposal *llm.CommandProposal) (*executor.ExecutionResult, error)

	// Renderer turns a proposal+safety+followUpNotes triple into a string for
	// the plain UI banner. Required.
	Renderer func(proposal *llm.CommandProposal, result *safety.SafetyCheckResult, followUpNotes []FollowUpNote) string

	// AnswerRenderer renders an AnswerResponse for answer-mode runs.
	AnswerRenderer func(answer *llm.AnswerResponse) string
}
