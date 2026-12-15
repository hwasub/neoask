package screens

import (
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/ui/rich/theme"
)

// TextInputModel hosts a single bubbles/textinput field with a header.
type TextInputModel struct {
	header      string
	title       string
	description string
	submitLabel string
	input       textinput.Model
	cancel      bool
	back        bool
	submitted   bool
	value       string
	allowEmpty  bool
	canGoBack   bool
}

// NewTextInputModel builds a TextInputModel.
//
// `allowEmpty=false` means Enter on an empty value re-prompts. `initial`
// pre-populates the field. `submitLabel` is rendered below the input.
func NewTextInputModel(header, title, description, initial, submitLabel string, allowEmpty bool) TextInputModel {
	ti := textinput.New()
	ti.Focus()
	ti.SetValue(initial)
	ti.CharLimit = 4096
	return TextInputModel{
		header:      header,
		title:       title,
		description: description,
		submitLabel: submitLabel,
		input:       ti,
		allowEmpty:  allowEmpty,
	}
}

func (m TextInputModel) WithBack() TextInputModel {
	m.canGoBack = true
	return m
}

func (m TextInputModel) Back() bool { return m.back }

func (m TextInputModel) Init() tea.Cmd { return textinput.Blink }

// Value returns the user's submitted text.
func (m TextInputModel) Value() string { return m.value }

// Cancelled reports whether the user pressed Esc / Ctrl+C.
func (m TextInputModel) Cancelled() bool { return m.cancel }

func (m TextInputModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok {
		switch k.String() {
		case "ctrl+c", "esc":
			m.back = m.canGoBack && k.String() == "esc"
			m.cancel = true
			return m, tea.Quit
		case "enter":
			v := m.input.Value()
			if !m.allowEmpty && len(stringTrim(v)) == 0 {
				return m, nil
			}
			m.value = v
			m.submitted = true
			return m, tea.Quit
		}
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m TextInputModel) View() string {
	parts := []string{}
	if m.header != "" {
		parts = append(parts, m.header)
	}
	titleStyle := lipgloss.NewStyle().Foreground(theme.Accent).Bold(true)
	parts = append(parts, titleStyle.Render(m.title))
	if m.description != "" {
		parts = append(parts, lipgloss.NewStyle().Foreground(theme.Muted).Render(m.description))
	}
	parts = append(parts, lipgloss.NewStyle().Foreground(theme.Accent).Render("┃ ")+m.input.View())
	cancelHint := i18n.T("ui.rich.help.cancel_hint")
	if m.canGoBack {
		cancelHint = i18n.T("ui.rich.help.back_hint")
	}
	footer := lipgloss.NewStyle().Foreground(theme.Muted).Render(i18n.T("ui.rich.help.submit_hint", m.submitLabel) + " · " + cancelHint)
	parts = append(parts, footer)
	return lipgloss.JoinVertical(lipgloss.Left, parts...) + "\n"
}

func stringTrim(s string) string {
	out := []rune{}
	for _, r := range s {
		if r != ' ' && r != '\t' && r != '\n' && r != '\r' {
			out = append(out, r)
		}
	}
	return string(out)
}
