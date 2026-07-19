package rich

import (
	"fmt"
	"io"

	tea "github.com/charmbracelet/bubbletea"
)

// runOptions tunes how a prompt program runs. `in` and `out` must be non-nil;
// the wiring layer (BuildRichPromptIO) is responsible for plumbing real
// streams through.
type runOptions struct {
	in     io.Reader
	out    io.Writer
	teaOpt []tea.ProgramOption
}

// runProgram drives one tea.Program to completion and returns the final
// model. Each PromptIO method spins up its own short-lived program. We do
// Mouse-enabled prompts use AltScreen so mouse coordinates map to the model's
// own viewport and the surrounding terminal is restored before execution.
func runProgram(model tea.Model, opt runOptions) (tea.Model, error) {
	options := []tea.ProgramOption{tea.WithInput(opt.in), tea.WithOutput(opt.out)}
	options = append(options, opt.teaOpt...)
	prog := tea.NewProgram(model, options...)
	final, err := prog.Run()
	if err != nil {
		return nil, fmt.Errorf("rich ui: program run failed: %w", err)
	}
	return final, nil
}
