package history

import (
	"bufio"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/executor"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/redact"
)

type Decision string

const (
	DecisionRan        Decision = "ran"
	DecisionEdited     Decision = "edited"
	DecisionFollowedUp Decision = "followed_up"
	DecisionCancelled  Decision = "cancelled"
	DecisionBlocked    Decision = "blocked"
	DecisionAnswered   Decision = "answered"
)

type StdinPreview struct {
	Bytes          int    `json:"bytes"`
	Truncated      bool   `json:"truncated"`
	ContentPreview string `json:"contentPreview"`
}

type ExecutionConfirmation struct {
	Required     bool   `json:"required"`
	Acknowledged bool   `json:"acknowledged"`
	Method       string `json:"method,omitempty"`
}

const (
	PurposeUserCommand  = "user_command"
	PurposeContextProbe = "context_probe"
)

// Entry is one persisted history row. Proposal, answer, classification, and
// execution carry typed payloads; redaction runs in Append.
type Entry struct {
	ID                 string                    `json:"id"`
	Timestamp          string                    `json:"timestamp"`
	CWD                string                    `json:"cwd"`
	OS                 string                    `json:"os"`
	Shell              string                    `json:"shell"`
	UserPrompt         string                    `json:"userPrompt"`
	ResponseMode       string                    `json:"responseMode"`
	Proposal           *llm.CommandProposal      `json:"proposal,omitempty"`
	Answer             *llm.AnswerResponse       `json:"answer,omitempty"`
	Classification     *classifier.Result        `json:"classification,omitempty"`
	Execution          *executor.ExecutionResult `json:"execution,omitempty"`
	Confirmation       *ExecutionConfirmation    `json:"confirmation,omitempty"`
	Decision           Decision                  `json:"decision"`
	Purpose            string                    `json:"purpose"`
	Provider           string                    `json:"provider"`
	Model              string                    `json:"model"`
	ClassifierProvider string                    `json:"classifierProvider,omitempty"`
	ClassifierModel    string                    `json:"classifierModel,omitempty"`
	StdinPreview       *StdinPreview             `json:"stdinPreview,omitempty"`
}

func NewID(now time.Time) string {
	return now.UTC().Format(time.RFC3339Nano) + "-" + uuid.NewString()
}

func Append(filePath string, entry Entry) error {
	if err := os.MkdirAll(filepath.Dir(filePath), 0o700); err != nil {
		return err
	}
	redacted, err := redactEntry(entry)
	if err != nil {
		return err
	}
	line, err := json.Marshal(redacted)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	f, err := os.OpenFile(filePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(line); err != nil {
		return err
	}
	_ = os.Chmod(filePath, 0o600)
	return nil
}

func Read(filePath string) ([]Entry, error) {
	f, err := os.Open(filePath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []Entry
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var e Entry
		if err := json.Unmarshal(line, &e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// redactEntry produces a copy of `e` with user/LLM-generated content scrubbed
// of secrets via the redact package. Typed payloads round-trip through JSON
// so the redactor can walk arbitrary nested structures.
func redactEntry(e Entry) (Entry, error) {
	e.UserPrompt = redact.Text(e.UserPrompt)

	if e.Proposal != nil {
		v, err := redactValue(e.Proposal)
		if err != nil {
			return e, err
		}
		var out llm.CommandProposal
		if err := json.Unmarshal(v, &out); err != nil {
			return e, err
		}
		e.Proposal = &out
	}
	if e.Answer != nil {
		v, err := redactValue(e.Answer)
		if err != nil {
			return e, err
		}
		var out llm.AnswerResponse
		if err := json.Unmarshal(v, &out); err != nil {
			return e, err
		}
		e.Answer = &out
	}
	if e.Classification != nil {
		v, err := redactValue(e.Classification)
		if err != nil {
			return e, err
		}
		var out classifier.Result
		if err := json.Unmarshal(v, &out); err != nil {
			return e, err
		}
		e.Classification = &out
	}
	if e.Execution != nil {
		v, err := redactValue(e.Execution)
		if err != nil {
			return e, err
		}
		var out executor.ExecutionResult
		if err := json.Unmarshal(v, &out); err != nil {
			return e, err
		}
		e.Execution = &out
	}
	if e.StdinPreview != nil {
		preview := *e.StdinPreview
		preview.ContentPreview = redact.Text(preview.ContentPreview)
		e.StdinPreview = &preview
	}
	return e, nil
}

func redactValue(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var any_ any
	if err := json.Unmarshal(b, &any_); err != nil {
		return nil, err
	}
	redacted := redact.Unknown(any_)
	return json.Marshal(redacted)
}
