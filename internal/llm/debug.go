package llm

import (
	"encoding/json"
	"fmt"

	"github.com/hwasub/neoask/internal/redact"
)

type DebugEvent struct {
	Provider string
	Model    string
	Phase    string
	Message  string
	Data     any
}

// DebugLogger is the optional adapter introspection callback. Adapters call
// it with request/response/validation events. Implementations must be
// goroutine-safe; the writer typically dumps to stderr behind --verbose.
type DebugLogger func(event DebugEvent)

// FormatDebugEvent renders an event as a single string. The data payload is
// redacted and truncated to 12 000 UTF-8 bytes to bound terminal width.
func FormatDebugEvent(event DebugEvent) string {
	header := fmt.Sprintf("[neoask:llm] %s/%s %s: %s",
		event.Provider, event.Model, event.Phase, event.Message)
	if event.Data == nil {
		return header
	}
	body := redact.Text(stringifyDebugData(event.Data))
	body = redact.TruncateUTF8(body, 12000)
	return header + "\n" + body
}

// stringifyDebugData renders any value as JSON. A marshalling error is
// surfaced to the caller rather than silently substituting "[Circular]" —
// circular refs in Go would be a programming error, not data.
func stringifyDebugData(data any) string {
	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Sprintf("[Unserializable debug data: %v]", err)
	}
	return string(b)
}
