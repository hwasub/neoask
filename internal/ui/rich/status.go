package rich

import (
	"context"
	"io"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/hwasub/neoask/internal/ui/plain"
	"github.com/hwasub/neoask/internal/ui/rich/theme"
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

const spinnerInterval = 80 * time.Millisecond

var spinnerStyle = lipgloss.NewStyle().Foreground(theme.Accent)

// WithStatus animates a braille spinner in the accent color on stderr. Rich
// mode is only selected when every stream is a TTY, so the animated path is
// always taken; a nil stream still short-circuits for tests.
func WithStatus[T any](
	ctx context.Context,
	label string,
	stream io.Writer,
	runner func(context.Context) (T, error),
) (T, error) {
	decorate := func(frame string) string { return spinnerStyle.Render(frame) }
	return plain.WithStatusAnimated(ctx, label, stream, true, spinnerFrames, spinnerInterval, decorate, runner)
}
