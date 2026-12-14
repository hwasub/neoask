package cli

import (
	"io"
	"os"

	"github.com/charmbracelet/x/term"

	"github.com/hwasub/neoask/internal/ask"
	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/paths"
)

type askInput struct {
	reader   io.Reader
	terminal *os.File
}

func openControlTerminal() (*os.File, error) {
	terminal, err := os.Open(paths.ControlTerminal())
	if err != nil {
		return nil, err
	}
	if !term.IsTerminal(terminal.Fd()) {
		_ = terminal.Close()
		return nil, os.ErrInvalid
	}
	return terminal, nil
}

func selectAskInput(options ask.AskCliOptions, piped, canPrompt bool, open func() (*os.File, error)) (askInput, error) {
	if !piped {
		return askInput{reader: os.Stdin}, nil
	}
	if options.DryRun || options.Answer {
		return askInput{reader: previewInput{}}, nil
	}
	if !canPrompt {
		return askInput{}, apperrors.Usage("error.ask.stdin_no_terminal")
	}
	terminal, err := open()
	if err != nil {
		return askInput{}, apperrors.Usage("error.ask.stdin_no_terminal").WithCause(err)
	}
	return askInput{reader: terminal, terminal: terminal}, nil
}

type previewInput struct{}

func (previewInput) Read([]byte) (int, error) {
	return 0, apperrors.Usage("error.ask.stdin_clarification")
}

func (in askInput) disclosurePrompt(prompt ask.PromptIO) ask.PromptIO {
	if _, preview := in.reader.(previewInput); preview {
		return nil
	}
	return prompt
}
