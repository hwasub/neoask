package history

import (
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

// Append writes one row. A write that would push the file past maxBytes first
// moves the current file to rotatedPath, replacing the older one.
func Append(filePath string, entry Entry, maxBytes int) error {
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
	if err := rotate(filePath, len(line), maxBytes); err != nil {
		return err
	}
	f, err := os.OpenFile(filePath, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	// A previous write may have stopped mid-record. Keep its bytes separate.
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() > 0 {
		var last [1]byte
		if _, err := f.ReadAt(last[:], info.Size()-1); err != nil {
			return err
		}
		if last[0] != '\n' {
			line = append([]byte{'\n'}, line...)
		}
	}
	if _, err := f.Write(line); err != nil {
		return err
	}
	_ = os.Chmod(filePath, 0o600)
	return nil
}

func rotatedPath(filePath string) string { return filePath + ".1" }

func rotate(filePath string, added, maxBytes int) error {
	info, err := os.Stat(filePath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || info.Size()+int64(added) <= int64(maxBytes) {
		return nil
	}
	return os.Rename(filePath, rotatedPath(filePath))
}

// Clear removes every recorded row, including the rotated file.
func Clear(filePath string) error {
	if err := os.Remove(rotatedPath(filePath)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.WriteFile(filePath, nil, 0o600)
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
