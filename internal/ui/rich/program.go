package rich

import (
	"fmt"
	"io"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/hwasub/neoask/internal/ui/decision"
)

// runOptions tunes how a prompt program runs. `in` and `out` must be non-nil;
// the wiring layer (BuildRichPromptIO) is responsible for plumbing real
// streams through.
type runOptions struct {
	in      io.Reader
	out     io.Writer
	profile colorprofile.Profile
}

// runProgram drives one short-lived tea.Program to completion. The
// models choose the alternate screen, mouse tracking and cursor in View.
func runProgram(model tea.Model, opt runOptions) (tea.Model, error) {
	prog := tea.NewProgram(model, tea.WithInput(opt.in), tea.WithOutput(opt.out), tea.WithColorProfile(opt.profile))
	if _, err := decision.FreshInput(opt.in); err != nil {
		return nil, err
	}
	final, err := prog.Run()
	if err != nil {
		return nil, fmt.Errorf("rich ui: program run failed: %w", err)
	}
	return final, nil
}
