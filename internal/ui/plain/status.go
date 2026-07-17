package plain

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/hwasub/neoask/internal/i18n"
)

// statusFrameInterval is how often the spinner advances. ~120 ms keeps the
// throughput tame on dumb pipes that briefly look like TTYs and matches the
// cadence of the rich-UI bubbletea spinner.
const statusFrameInterval = 120 * time.Millisecond

// statusFrames is the rotating glyph set for the inline spinner. Plain ASCII
// keeps non-UTF-8 terminals safe.
var statusFrames = []rune{'|', '/', '-', '\\'}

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
	if stream == nil {
		return runner(ctx)
	}
	if !isTTY {
		fmt.Fprintf(stream, "%s\n", label)
		return runner(ctx)
	}

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(statusFrameInterval)
		defer ticker.Stop()
		// Immediate first frame so the user sees something before the first
		// tick fires.
		writeStatusFrame(stream, label, statusFrames[0])
		idx := 1
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				writeStatusFrame(stream, label, statusFrames[idx%len(statusFrames)])
				idx++
			}
		}
	}()

	result, err := runner(ctx)
	close(stop)
	wg.Wait()
	clearStatusLine(stream, label)
	return result, err
}

func writeStatusFrame(stream io.Writer, label string, frame rune) {
	fmt.Fprintf(stream, "\r%s %c", label, frame)
}

func clearStatusLine(stream io.Writer, label string) {
	// `len(label)+2` covers the space + glyph that writeStatusFrame writes.
	pad := len(label) + 2
	fmt.Fprintf(stream, "\r%*s\r", pad, "")
}

// AskingModelLabel returns the localized "asking model" status label.
func AskingModelLabel() string {
	return i18n.T("ui.plain.status.asking_model")
}

// AskingSaferAlternativeLabel returns the localized status label.
func AskingSaferAlternativeLabel() string {
	return i18n.T("ui.plain.status.asking_safer_alternative")
}

// CheckingClassificationLabel returns the localized status label.
func CheckingClassificationLabel() string {
	return i18n.T("ui.plain.status.checking_classification")
}

// ExecutingLabel returns the localized status label.
func ExecutingLabel() string {
	return i18n.T("ui.plain.status.executing")
}
