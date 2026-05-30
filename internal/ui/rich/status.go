package rich

import (
	"context"
	"io"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/hwasub/neoask/internal/ui/rich/screens"
)

type loadingDoneMsg struct{}

type loadingStatusModel struct {
	screens.LoadingModel
	done <-chan struct{}
}

func (m loadingStatusModel) Init() tea.Cmd {
	return tea.Batch(m.LoadingModel.Init(), waitForLoadingDone(m.done))
}

func (m loadingStatusModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(loadingDoneMsg); ok {
		return m, tea.Quit
	}
	updated, cmd := m.LoadingModel.Update(msg)
	if next, ok := updated.(screens.LoadingModel); ok {
		m.LoadingModel = next
	}
	return m, cmd
}

func waitForLoadingDone(done <-chan struct{}) tea.Cmd {
	return func() tea.Msg {
		<-done
		return loadingDoneMsg{}
	}
}

func WithStatus[T any](
	ctx context.Context,
	request string,
	label string,
	stream io.Writer,
	runner func(context.Context) (T, error),
) (T, error) {
	if stream == nil {
		return runner(ctx)
	}

	type result struct {
		value T
		err   error
	}
	done := make(chan struct{})
	resultCh := make(chan result, 1)
	go func() {
		value, err := runner(ctx)
		resultCh <- result{value: value, err: err}
		close(done)
	}()

	header := RenderHeader()
	if request != "" {
		header += "\n" + RenderRequest(request)
	}
	model := loadingStatusModel{
		LoadingModel: screens.NewLoadingModel(header, label),
		done:         done,
	}
	_, runErr := runProgram(model, runOptions{
		in:  nil,
		out: stream,
	})
	r := <-resultCh
	if runErr != nil && r.err == nil {
		var zero T
		return zero, runErr
	}
	return r.value, r.err
}
