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
	"github.com/sheeki03/neoask/internal/redact"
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

// Entry mirrors the TypeScript HistoryEntry. Proposal / Answer / Safety /
// Execution carry the encoded payloads as raw JSON for now; their typed
// schemas land in S2 (safety) and S3 (LLM). Append/read works identically.
type Entry struct {
	ID           string           `json:"id"`
	Timestamp    string           `json:"timestamp"`
	CWD          string           `json:"cwd"`
	OS           string           `json:"os"`
	Shell        string           `json:"shell"`
	UserPrompt   string           `json:"userPrompt"`
	ResponseMode string           `json:"responseMode"`
	Proposal     *json.RawMessage `json:"proposal,omitempty"`
	Answer       *json.RawMessage `json:"answer,omitempty"`
	Safety       *json.RawMessage `json:"safety,omitempty"`
	Execution    *json.RawMessage `json:"execution,omitempty"`
	Decision     Decision         `json:"decision"`
	Provider     string           `json:"provider"`
	Model        string           `json:"model"`
	StdinPreview *StdinPreview    `json:"stdinPreview,omitempty"`
}

func NewID(now time.Time) string {
	return now.UTC().Format(time.RFC3339Nano) + "-" + uuid.NewString()
}

func Append(filePath string, entry Entry) error {
	if err := os.MkdirAll(filepath.Dir(filePath), 0o700); err != nil {
		return err
	}
	redacted := redactEntry(entry)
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

func redactEntry(e Entry) Entry {
	e.UserPrompt = redact.Text(e.UserPrompt)
	e.Proposal = redactRaw(e.Proposal)
	e.Answer = redactRaw(e.Answer)
	e.Safety = redactRaw(e.Safety)
	e.Execution = redactRaw(e.Execution)
	if e.StdinPreview != nil {
		preview := *e.StdinPreview
		preview.ContentPreview = redact.Text(preview.ContentPreview)
		e.StdinPreview = &preview
	}
	return e
}

func redactRaw(raw *json.RawMessage) *json.RawMessage {
	if raw == nil {
		return nil
	}
	var anyVal any
	if err := json.Unmarshal(*raw, &anyVal); err != nil {
		return raw
	}
	redacted := redact.Unknown(anyVal)
	bytes, err := json.Marshal(redacted)
	if err != nil {
		return raw
	}
	out := json.RawMessage(bytes)
	return &out
}
