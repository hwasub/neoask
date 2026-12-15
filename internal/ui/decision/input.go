package decision

import (
	"io"
	"os"

	"github.com/charmbracelet/x/term"

	apperrors "github.com/hwasub/neoask/internal/errors"
)

// A terminal can queue Enter while the model is still preparing the command.
// Scripted readers, including --no-stdin pipes, must keep their input.
func FreshInput(in io.Reader) (bool, error) {
	f, ok := in.(*os.File)
	if !ok || !term.IsTerminal(f.Fd()) {
		return false, nil
	}
	if err := flushInput(f.Fd()); err != nil {
		return false, apperrors.Safety("error.ask.approval_input").WithCause(err)
	}
	return true, nil
}
