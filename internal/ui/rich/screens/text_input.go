package screens

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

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
	width       int
	height      int
	scroll      int
}

// NewTextInputModel builds a TextInputModel.
//
// `allowEmpty=false` means Enter on an empty value re-prompts. `initial`
// pre-populates the field. `submitLabel` is rendered below the input.
func NewTextInputModel(header, title, description, initial, submitLabel string, allowEmpty bool) TextInputModel {
	ti := newInput(4096)
	ti.Focus()
	ti.SetValue(initial)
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

func (m TextInputModel) Init() tea.Cmd { return nil }

// Value returns the user's submitted text.
func (m TextInputModel) Value() string { return m.value }

// Cancelled reports whether the user pressed Esc / Ctrl+C.
func (m TextInputModel) Cancelled() bool { return m.cancel }

func (m TextInputModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		m.width, m.height = size.Width, size.Height
		fitInput(&m.input, m.width-2)
		m.scroll = min(m.scroll, m.question().last)
		return m, nil
	}
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.String() {
		case "pgup", "pgdown":
			v := m.question()
			delta := v.page
			if k.String() == "pgup" {
				delta = -delta
			}
			m.scroll = v.move(m.scroll, delta)
			return m, nil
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

func (m TextInputModel) question() viewport {
	parts := []string{}
	if m.header != "" {
		parts = append(parts, m.header)
	}
	parts = append(parts, lipgloss.NewStyle().Foreground(theme.Accent).Bold(true).Render(wrap(m.title, m.width)))
	if m.description != "" {
		parts = append(parts, lipgloss.NewStyle().Foreground(theme.Muted).Render(wrap(m.description, m.width)))
	}
	return scrollRows(linesOf(strings.Join(parts, "\n")), 0, availableRows(m.height, false)-1, m.scroll, m.width, false)
}

func (m TextInputModel) View() tea.View {
	parts := m.question().lines
	inputRow := len(parts)
	parts = append(parts, accentStyle.Render("┃ ")+m.input.View())
	cancelHint := i18n.T("ui.rich.help.cancel_hint")
	if m.canGoBack {
		cancelHint = i18n.T("ui.rich.help.back_hint")
	}
	footer := i18n.T("ui.rich.help.submit_hint", m.submitLabel) + " · " + cancelHint
	if len(parts)+lipgloss.Height(wrap(footer, m.width)) <= availableRows(m.height, false) {
		parts = append(parts, lipgloss.NewStyle().Foreground(theme.Muted).Render(wrap(footer, m.width)))
	}
	view := screenView(strings.Join(parts, "\n"), false)
	view.Cursor = inputCursor(m.input, 2, inputRow)
	return view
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
