package rich

import (
	"fmt"
	"io"
	"os"

	tea "github.com/charmbracelet/bubbletea"
)

// runOptions tunes how a prompt program runs.
type runOptions struct {
	in     io.Reader
	out    io.Writer
	teaOpt []tea.ProgramOption
}

// runProgram drives one tea.Program to completion and returns the final
// model.
//
// Each PromptIO method spins up its own short-lived program. We do NOT use
// AltScreen — prompts render inline so the surrounding banner / proposal
// screen stays in scrollback when the program finishes (matches TS ink's
// per-prompt render+unmount lifecycle).
func runProgram(model tea.Model, opt runOptions) (tea.Model, error) {
	in := opt.in
	if in == nil {
		in = os.Stdin
	}
	out := opt.out
	if out == nil {
		out = os.Stderr
	}
	options := []tea.ProgramOption{tea.WithInput(in), tea.WithOutput(out)}
	options = append(options, opt.teaOpt...)
	prog := tea.NewProgram(model, options...)
	final, err := prog.Run()
	if err != nil {
		return nil, fmt.Errorf("rich ui: program run failed: %w", err)
	}
	return final, nil
}
