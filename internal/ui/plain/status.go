package plain

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"

	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
)

// statusFrameInterval is how often the plain spinner advances. ~120 ms keeps
// the throughput tame on dumb pipes that briefly look like TTYs.
const statusFrameInterval = 120 * time.Millisecond

// statusFrames is the rotating glyph set for the inline spinner. Plain ASCII
// keeps non-UTF-8 terminals safe.
var statusFrames = []string{"|", "/", "-", "\\"}

// WithStatus runs `runner` and, while it runs, signals progress to the user.
//
// On a TTY (`isTTY=true`), a goroutine writes the label followed by a
// rotating glyph and rewrites the line in place via `\r`; once `runner`
// returns, the line is overwritten with whitespace + `\r` so the next bit of
// output starts at column 0. On non-TTY streams the helper prints the label
// once with a trailing newline and runs without animation, which is what CI
// logs and dumb terminals expect.
//
// `stream` is the place the status line is written; the proposal/answer
// renderers continue to write to a separate stream. Passing nil disables the
// status line entirely (handy for tests).
func WithStatus[T any](ctx context.Context, label string, stream io.Writer, isTTY bool, runner func(context.Context) (T, error)) (T, error) {
	return WithStatusAnimated(ctx, label, stream, isTTY, nil, 0, nil, runner)
}

// WithStatusAnimated is WithStatus with a custom frameset, cadence, and an
// optional frame decorator (the rich UI passes braille frames rendered in the
// accent color). Frames must occupy one terminal cell each so the in-place
// rewrite covers the previous frame. Zero-value frames/interval/decorate fall
// back to the plain defaults.
func WithStatusAnimated[T any](
	ctx context.Context,
	label string,
	stream io.Writer,
	isTTY bool,
	frames []string,
	interval time.Duration,
	decorate func(string) string,
	runner func(context.Context) (T, error),
) (T, error) {
	if stream == nil {
		return runner(ctx)
	}
	if !isTTY {
		fmt.Fprintf(stream, "%s\n", label)
		return runner(ctx)
	}
	if len(frames) == 0 {
		frames = statusFrames
	}
	if interval <= 0 {
		interval = statusFrameInterval
	}
	if decorate == nil {
		decorate = func(frame string) string { return frame }
	}

	var retry atomic.Uint32
	ctx = llm.WithRetryObserver(ctx, func(reason llm.RetryReason) { retry.Store(uint32(reason)) })
	started := time.Now()
	statusFor := func(elapsed time.Duration, reason llm.RetryReason) string {
		return fitStatus(statusLabel(label, elapsed, reason), streamWidth(stream))
	}
	lastLabel := statusFor(0, llm.RetryReason(0))
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		// Immediate first frame so the user sees something before the first
		// tick fires.
		writeStatusFrame(stream, lastLabel, decorate(frames[0]))
		idx := 1
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				nextLabel := statusFor(time.Since(started), llm.RetryReason(retry.Load()))
				if lipgloss.Width(nextLabel) < lipgloss.Width(lastLabel) {
					clearStatusLine(stream, lastLabel)
				}
				writeStatusFrame(stream, nextLabel, decorate(frames[idx%len(frames)]))
				lastLabel = nextLabel
				idx++
			}
		}
	}()

	result, err := runner(ctx)
	close(stop)
	wg.Wait()
	clearStatusLine(stream, lastLabel)
	return result, err
}

func statusLabel(label string, elapsed time.Duration, retry llm.RetryReason) string {
	switch retry {
	case llm.TransientRetry:
		label += " · " + i18n.T("diagnostics.transient")
	case llm.SchemaRetry:
		label += " · " + i18n.T("diagnostics.schema")
	case llm.ProviderFallback:
		label += " · " + i18n.T("diagnostics.fallback")
	}
	if elapsed >= time.Second {
		label += " · " + i18n.T("ui.plain.status.elapsed", int(elapsed/time.Second))
	}
	return label
}

// fitStatus keeps the label and its spinner on one row: "\r" only returns to
// the start of the last row, so a wrapped line could not be rewritten.
func fitStatus(label string, width int) string {
	if width <= 0 {
		return label
	}
	return ansi.Truncate(label, max(1, width-3), "…")
}

func streamWidth(stream io.Writer) int {
	if colored, ok := stream.(*colorprofile.Writer); ok {
		stream = colored.Forward
	}
	file, ok := stream.(*os.File)
	if !ok {
		return 0
	}
	width, _, err := term.GetSize(file.Fd())
	if err != nil {
		return 0
	}
	return width
}

func writeStatusFrame(stream io.Writer, label, frame string) {
	fmt.Fprintf(stream, "\r%s %s", label, frame)
}

func clearStatusLine(stream io.Writer, label string) {
	// Space + one-cell glyph after the label; ANSI styling adds no cells.
	pad := lipgloss.Width(label) + 2
	fmt.Fprintf(stream, "\r%*s\r", pad, "")
}

// AskingModelLabel returns the localized "asking model" status label.
func AskingModelLabel() string {
	return i18n.T("ui.plain.status.asking_model")
}

// CheckingClassificationLabel returns the localized status label.
func CheckingClassificationLabel() string {
	return i18n.T("ui.plain.status.checking_classification")
}
