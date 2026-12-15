package screens

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/ui/rich/theme"
)

type ConfirmationModel struct {
	expected  string
	choices   []string
	heading   string
	warning   string
	subject   string
	input     textinput.Model
	confirmed bool
	clicked   bool
	cancelled bool
	mismatch  bool
	mouse     bool
	width     int
	height    int
}

func NewConfirmationModel(heading, warning, subject, expected string, choices []string) ConfirmationModel {
	input := textinput.New()
	input.Focus()
	input.CharLimit = 128
	return ConfirmationModel{
		expected: expected, choices: append([]string(nil), choices...),
		heading: heading, warning: warning, subject: subject, input: input, mouse: true,
	}
}

func (m ConfirmationModel) WithMouse(enabled bool) ConfirmationModel {
	m.mouse = enabled
	return m
}

func (m ConfirmationModel) Init() tea.Cmd { return textinput.Blink }

func (m ConfirmationModel) Confirmed() bool { return m.confirmed }

func (m ConfirmationModel) Cancelled() bool { return m.cancelled }

func (m ConfirmationModel) Clicked() bool { return m.clicked }

func (m ConfirmationModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		m.width, m.height = size.Width, size.Height
		return m, nil
	}
	if mouse, ok := msg.(tea.MouseMsg); ok && m.mouse {
		if mouse.Action == tea.MouseActionPress && mouse.Button == tea.MouseButtonLeft {
			if choice, found := m.choiceAt(mouse.X, mouse.Y); found {
				if choice == m.expected {
					m.confirmed = true
					m.clicked = true
					return m, tea.Quit
				}
				m.mismatch = true
				return m, nil
			}
		}
		return m, nil
	}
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

func (m ConfirmationModel) choiceAt(x, y int) (string, bool) {
	if m.height > 0 {
		y += max(0, lipgloss.Height(m.View())-m.height)
	}
	if y != 3+lipgloss.Height(m.wrappedSubject()) {
		return "", false
	}
	start := 2
	for _, choice := range m.choices {
		width := utf8.RuneCountInString(choice) + 2
		if x >= start && x < start+width {
			return choice, true
		}
		start += width + 3
	}
	return "", false
}

func (m ConfirmationModel) wrappedSubject() string {
	if m.width <= 2 {
		return m.subject
	}
	return ansi.Hardwrap(m.subject, m.width-2, true)
}

func (m ConfirmationModel) View() string {
	red := lipgloss.NewStyle().Foreground(theme.Block).Bold(true)
	dim := lipgloss.NewStyle().Foreground(theme.Muted)
	accent := lipgloss.NewStyle().Foreground(theme.Accent)
	prompt := i18n.T("ui.shared.confirmation.prompt_typed")
	if m.mouse {
		prompt = i18n.T("ui.shared.confirmation.prompt")
	}
	parts := []string{
		red.Render("■ " + m.heading),
		"  " + m.warning,
		accent.Render("❯ ") + m.wrappedSubject(),
		"  " + i18n.T("ui.shared.confirmation.target", m.expected),
		"  " + renderConfirmationChoices(m.choices, m.expected),
		"  " + prompt,
		accent.Render("┃ ") + m.input.View(),
	}
	if m.mismatch {
		parts = append(parts, "  "+red.Render(i18n.T("ui.shared.confirmation.mismatch")))
	}
	help := i18n.T("ui.rich.confirmation.help_typed")
	if m.mouse {
		help = i18n.T("ui.rich.confirmation.help")
	}
	parts = append(parts, dim.Render(help))
	return lipgloss.JoinVertical(lipgloss.Left, parts...) + "\n"
}

func renderConfirmationChoices(choices []string, expected string) string {
	buttons := make([]string, len(choices))
	for index, choice := range choices {
		style := lipgloss.NewStyle().Foreground(theme.White)
		if choice == expected {
			style = style.Foreground(theme.Accent)
		}
		buttons[index] = style.Render("[" + choice + "]")
	}
	return strings.Join(buttons, "   ")
}
