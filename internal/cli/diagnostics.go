package cli

import (
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/redact"
)

func newRequestDiagnostics(stderr io.Writer, verbose bool) llm.DebugLogger {
	if !verbose {
		return nil
	}
	var mu sync.Mutex
	count := 0
	return func(event llm.DebugEvent) {
		mu.Lock()
		defer mu.Unlock()
		count++
		phase := "diagnostics.proposal"
		switch event.Phase {
		case llm.ReviewRequest:
			phase = "diagnostics.review"
		case llm.AnswerRequest:
			phase = "diagnostics.answer"
		}
		parts := []string{fmt.Sprintf("[neoask:llm] #%d %s", count, i18n.T(phase))}
		switch event.Retry {
		case llm.TransientRetry:
			parts = append(parts, i18n.T("diagnostics.transient"))
		case llm.SchemaRetry:
			parts = append(parts, i18n.T("diagnostics.schema"))
		case llm.ProviderFallback:
			parts = append(parts, i18n.T("diagnostics.fallback"))
		}
		if event.HTTPStatus != 0 {
			parts = append(parts, fmt.Sprintf("HTTP %d", event.HTTPStatus))
		} else {
			parts = append(parts, i18n.T("diagnostics.no_response"))
		}
		parts = append(parts, fmt.Sprintf("%dms", event.Elapsed.Milliseconds()))
		if event.Tokens != nil {
			parts = append(parts, i18n.T("diagnostics.tokens", *event.Tokens))
		}
		fmt.Fprintln(stderr, redact.Text(strings.Join(parts, " · ")))
	}
}
