package plain_test

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/ui/plain"
)

// On a non-TTY stream the helper prints the label once with a newline and no
// spinner glyphs.
func TestWithStatus_NonTTY_PrintsLabelOnce(t *testing.T) {
	var buf bytes.Buffer
	got, err := plain.WithStatus(context.Background(), "Asking model", &buf, false, func(ctx context.Context) (int, error) {
		time.Sleep(10 * time.Millisecond)
		return 42, nil
	})
	require.NoError(t, err)
	assert.Equal(t, 42, got)
	assert.Equal(t, "Asking model\n", buf.String(), "non-TTY should be a single labelled line")
}

// On a TTY-marked stream the helper writes \r-prefixed frames while the task
// runs and clears the line when it returns.
func TestWithStatus_TTY_AnimatesAndClears(t *testing.T) {
	w := newSyncBuffer()
	got, err := plain.WithStatus(context.Background(), "Asking model", w, true, func(ctx context.Context) (string, error) {
		// Long enough for at least one tick (statusFrameInterval = 120ms).
		time.Sleep(160 * time.Millisecond)
		return "ok", nil
	})
	require.NoError(t, err)
	assert.Equal(t, "ok", got)
	out := w.String()
	// At least the immediate first frame must have appeared.
	assert.Contains(t, out, "\rAsking model |")
	// And a subsequent rotation char should be visible (`/`, `-`, or `\`).
	assert.True(t,
		strings.Contains(out, "/") || strings.Contains(out, "-") || strings.Contains(out, "\\"),
		"expected a rotated spinner frame, got: %q", out,
	)
	// The trailing clear should be a CR-padded blank ending in CR so the
	// next write starts at column 0.
	assert.True(t, strings.HasSuffix(out, "\r"), "trailing CR not present: %q", out)
}

// Passing a nil stream disables the helper entirely.
func TestWithStatus_NilStream_RunsRunner(t *testing.T) {
	got, err := plain.WithStatus(context.Background(), "ignored", nil, true, func(ctx context.Context) (int, error) {
		return 7, nil
	})
	require.NoError(t, err)
	assert.Equal(t, 7, got)
}

// syncBuffer serializes writes from the spinner goroutine and the test
// goroutine. Without it, race detector flags concurrent bytes.Buffer writes.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func newSyncBuffer() *syncBuffer { return &syncBuffer{} }

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func TestStatusShowsRetryWhileRequestIsPending(t *testing.T) {
	w := newSyncBuffer()
	_, err := plain.WithStatus(t.Context(), "Review", w, true, func(ctx context.Context) (int, error) {
		llm.NotifyRetry(ctx, llm.SchemaRetry)
		assert.Eventually(t, func() bool { return strings.Contains(w.String(), "Review · schema retry") }, 2*time.Second, 10*time.Millisecond)
		return 1, nil
	})
	require.NoError(t, err)
}
