package plain

import (
	"context"
	"fmt"
	"io"

	"github.com/sheeki03/neoask/internal/i18n"
)

// WithStatus mirrors a tiny subset of src/ui/status.ts withStatus. In plain
// mode there's no spinner: we print the label, run the task, and clear the
// label on completion when the stream supports CR.
//
// `runner` is the actual async task whose result this helper passes through.
func WithStatus[T any](ctx context.Context, label string, stream io.Writer, runner func(context.Context) (T, error)) (T, error) {
	if stream != nil {
		fmt.Fprintf(stream, "%s\n", label)
	}
	return runner(ctx)
}

// AskingModelLabel returns the localized "asking model" status label.
func AskingModelLabel() string {
	return i18n.T("ui.plain.status.asking_model")
}

// AskingSaferAlternativeLabel returns the localized status label.
func AskingSaferAlternativeLabel() string {
	return i18n.T("ui.plain.status.asking_safer_alternative")
}

// CheckingSafetyLabel returns the localized status label.
func CheckingSafetyLabel() string {
	return i18n.T("ui.plain.status.checking_safety")
}

// ExecutingLabel returns the localized status label.
func ExecutingLabel() string {
	return i18n.T("ui.plain.status.executing")
}

