package ask

import (
	"time"

	"github.com/sheeki03/neoask/internal/config"
	"github.com/sheeki03/neoask/internal/executor"
	"github.com/sheeki03/neoask/internal/history"
	"github.com/sheeki03/neoask/internal/llm"
	"github.com/sheeki03/neoask/internal/platform"
	"github.com/sheeki03/neoask/internal/redact"
	"github.com/sheeki03/neoask/internal/safety"
)

// historyValues is the variant payload shape per call to baseHistoryEntry.
type historyValues struct {
	Proposal  *llm.CommandProposal
	Answer    *llm.AnswerResponse
	Safety    *safety.SafetyCheckResult
	Execution *executor.ExecutionResult
	Decision  history.Decision
}

// baseHistoryEntry mirrors src/commands/askHistory.ts baseHistoryEntry.
func baseHistoryEntry(cfg config.Config, userPrompt string, mode llm.ResponseMode, cwd string, stdin llm.StdinContext, values historyValues) history.Entry {
	entry := history.Entry{
		ID:           history.NewID(time.Now()),
		Timestamp:    time.Now().UTC().Format(time.RFC3339Nano),
		CWD:          cwd,
		OS:           string(platform.DetectOS()),
		Shell:        string(platform.DetectShell(platform.MapEnv(envFromOS()), platform.DetectOS())),
		UserPrompt:   redact.Text(userPrompt),
		ResponseMode: string(mode),
		Provider:     string(cfg.LLM.Provider),
		Model:        cfg.LLM.Model,
		Decision:     values.Decision,
		Proposal:     values.Proposal,
		Answer:       values.Answer,
		Safety:       values.Safety,
		Execution:    values.Execution,
	}
	if stdin.Present {
		entry.StdinPreview = &history.StdinPreview{
			Bytes:          stdin.Bytes,
			Truncated:      stdin.Truncated,
			ContentPreview: redact.TruncateUTF8(stdin.ContentPreview, cfg.Stdin.HistoryPreviewBytes),
		}
	}
	return entry
}

func envFromOS() map[string]string {
	return nil
}
