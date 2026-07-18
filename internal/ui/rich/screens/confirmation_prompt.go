package screens

import (
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/ui/rich/theme"
)

type ConfirmationModel struct {
	expected  string
	input     textinput.Model
	confirmed bool
	cancelled bool
	mismatch  bool
}

func NewConfirmationModel(expected string) ConfirmationModel {
	input := textinput.New()
	input.Focus()
	input.CharLimit = 128
	return ConfirmationModel{expected: expected, input: input}
}

func (m ConfirmationModel) Init() tea.Cmd { return textinput.Blink }

func (m ConfirmationModel) Confirmed() bool { return m.confirmed }

func (m ConfirmationModel) Cancelled() bool { return m.cancelled }

func (m ConfirmationModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyMsg); ok {
		switch key.String() {
		case "ctrl+c", "esc":
			m.cancelled = true
			return m, tea.Quit
		case "enter":
			if m.input.Value() == m.expected {
				m.confirmed = true
				return m, tea.Quit
			}
			m.mismatch = true
			m.input.SetValue("")
			return m, nil
		}
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m ConfirmationModel) View() string {
	red := lipgloss.NewStyle().Foreground(theme.Block).Bold(true)
	dim := lipgloss.NewStyle().Foreground(theme.Muted)
	accent := lipgloss.NewStyle().Foreground(theme.Accent)
	parts := []string{
		red.Render("■ " + i18n.T("ui.shared.confirmation.heading")),
		"  " + i18n.T("ui.shared.confirmation.warning"),
		"  " + i18n.T("ui.shared.confirmation.prompt", m.expected),
		accent.Render("┃ ") + m.input.View(),
	}
	if m.mismatch {
		parts = append(parts, "  "+red.Render(i18n.T("ui.shared.confirmation.mismatch")))
	}
	parts = append(parts, dim.Render(i18n.T("ui.rich.confirmation.help")))
	return lipgloss.JoinVertical(lipgloss.Left, parts...) + "\n"
}
