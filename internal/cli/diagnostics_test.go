package cli

import (
	"bytes"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/llm"
)

func TestRequestDiagnostics(t *testing.T) {
	var output bytes.Buffer
	require.Nil(t, newRequestDiagnostics(&output, false))
	log := newRequestDiagnostics(&output, true)
	tokens := int64(33)
	log(llm.DebugEvent{Phase: llm.ProposalRequest, HTTPStatus: 200, Elapsed: 12 * time.Millisecond, Tokens: &tokens})
	log(llm.DebugEvent{Phase: llm.ReviewRequest, HTTPStatus: 429, Elapsed: 15 * time.Millisecond})
	log(llm.DebugEvent{Phase: llm.ReviewRequest, Retry: llm.TransientRetry, Elapsed: 125 * time.Millisecond})
	log(llm.DebugEvent{Phase: llm.AnswerRequest, Retry: llm.SchemaRetry, HTTPStatus: 200})
	assert.Equal(t, "[neoask:llm] #1 proposal · HTTP 200 · 12ms · 33 tokens\n"+
		"[neoask:llm] #2 review · HTTP 429 · 15ms\n"+
		"[neoask:llm] #3 review · transient retry · no HTTP response · 125ms\n"+
		"[neoask:llm] #4 answer · schema retry · HTTP 200 · 0ms\n", output.String())
}
