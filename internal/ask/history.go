package ask

import (
	"time"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/config"
	"github.com/hwasub/neoask/internal/executor"
	"github.com/hwasub/neoask/internal/history"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/platform"
	"github.com/hwasub/neoask/internal/redact"
)

// historyValues is the variant payload shape per call to baseHistoryEntry.
type historyValues struct {
	Proposal       *llm.CommandProposal
	Answer         *llm.AnswerResponse
	Classification *classifier.Result
	Execution      *executor.ExecutionResult
	Confirmation   *history.ExecutionConfirmation
	Decision       history.Decision
	Purpose        string
}

func baseHistoryEntry(runtime *Runtime, mode llm.ResponseMode, values historyValues) history.Entry {
	cfg := runtime.Config
	purpose := values.Purpose
	if purpose == "" {
		purpose = history.PurposeUserCommand
	}
	entry := history.Entry{
		ID:             history.NewID(time.Now()),
		Timestamp:      time.Now().UTC().Format(time.RFC3339Nano),
		CWD:            runtime.Cwd,
		OS:             string(historyOS(runtime.Context.OS)),
		Shell:          string(historyShell(runtime.Context.Shell)),
		UserPrompt:     redact.Text(runtime.Request),
		ResponseMode:   string(mode),
		Provider:       string(cfg.LLM.Provider),
		Model:          cfg.LLM.Model,
		Decision:       values.Decision,
		Purpose:        purpose,
		Proposal:       values.Proposal,
		Answer:         values.Answer,
		Classification: values.Classification,
		Execution:      values.Execution,
		Confirmation:   values.Confirmation,
	}
	classifierModel := config.ClassifierModel(cfg)
	entry.ClassifierProvider = string(classifierModel.Provider)
	entry.ClassifierModel = classifierModel.Model
	if runtime.Stdin.Present {
		entry.StdinPreview = &history.StdinPreview{
			Bytes:          runtime.Stdin.Bytes,
			Truncated:      runtime.Stdin.Truncated,
			ContentPreview: redact.TruncateUTF8(runtime.Stdin.ContentPreview, cfg.Stdin.HistoryPreviewBytes),
		}
	}
	return entry
}

func historyOS(os platform.OS) platform.OS {
	if os != "" {
		return os
	}
	return platform.DetectOS()
}

func historyShell(shell platform.Shell) platform.Shell {
	if shell != "" {
		return shell
	}
	return platform.ShellUnknown
}
