package screens

import (
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// LoadingModel renders a spinner with a status label.
//
// Mirrors src/ui/rich/screens.tsx LoadingScreen. Used by adapters that wrap
// long-running work (model calls, safety checks) but is not itself a
// PromptIO method — it is rendered transiently while a goroutine runs.
type LoadingModel struct {
	Header  string
	Label   string
	spinner spinner.Model
	done    bool
}

// NewLoadingModel constructs a LoadingModel with the canonical line spinner.
func NewLoadingModel(header, label string) LoadingModel {
	s := spinner.New()
	s.Spinner = spinner.Line
	s.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("51"))
	return LoadingModel{Header: header, Label: label, spinner: s}
}

func (m LoadingModel) Init() tea.Cmd { return m.spinner.Tick }

// SetDone marks the model as finished; the next Update returns tea.Quit.
func (m *LoadingModel) SetDone() { m.done = true }

func (m LoadingModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.done {
		return m, tea.Quit
	}
	if k, ok := msg.(tea.KeyMsg); ok {
		if k.String() == "ctrl+c" {
			return m, tea.Quit
		}
	}
	var cmd tea.Cmd
	m.spinner, cmd = m.spinner.Update(msg)
	return m, cmd
}

func (m LoadingModel) View() string {
	body := m.spinner.View() + " " + m.Label
	if m.Header != "" {
		return m.Header + "\n\n" + body + "\n"
	}
	return body + "\n"
}
