package screens

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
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
	input := newInput(128)
	input.Focus()
	return ConfirmationModel{
		expected: expected, choices: append([]string(nil), choices...),
		heading: heading, warning: warning, subject: subject, input: input, mouse: true,
	}
}

func (m ConfirmationModel) WithMouse(enabled bool) ConfirmationModel {
	m.mouse = enabled
	return m
}

func (m ConfirmationModel) Init() tea.Cmd { return nil }

func (m ConfirmationModel) Confirmed() bool { return m.confirmed }

func (m ConfirmationModel) Cancelled() bool { return m.cancelled }

func (m ConfirmationModel) Clicked() bool { return m.clicked }

func (m ConfirmationModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		m.width, m.height = size.Width, size.Height
		fitInput(&m.input, m.width-2)
		return m, nil
	}
	if mouse, ok := msg.(tea.MouseMsg); ok {
		mouse, click := mouse.(tea.MouseClickMsg)
		if m.mouse && click && mouse.Button == tea.MouseLeft {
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
	if key, ok := msg.(tea.KeyPressMsg); ok {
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
		content, _ := m.content()
		y += max(0, lipgloss.Height(content)+1-m.height)
	}
	y -= lipgloss.Height(m.beforeChoices())
	for row, choices := range m.choiceRows() {
		if row != y {
			continue
		}
		start := choiceIndent
		for _, choice := range choices {
			width := lipgloss.Width(choice) + 2
			if x >= start && x < start+width {
				return choice, true
			}
			start += width + choiceGap
		}
	}
	return "", false
}

const (
	choiceIndent = 2
	choiceGap    = 3
)

// choiceRows splits the number buttons into rows that fit the terminal.
func (m ConfirmationModel) choiceRows() [][]string {
	rows := [][]string{nil}
	used := choiceIndent
	for _, choice := range m.choices {
		width := lipgloss.Width(choice) + 2
		last := len(rows) - 1
		if m.width > 0 && len(rows[last]) > 0 && used+width > m.width {
			rows = append(rows, nil)
			last++
			used = choiceIndent
		}
		rows[last] = append(rows[last], choice)
		used += width + choiceGap
	}
	return rows
}

func (m ConfirmationModel) beforeChoices() string {
	return strings.Join([]string{
		lipgloss.NewStyle().Foreground(theme.Block).Bold(true).Render(hanging("■ ", m.heading, m.width)),
		hanging("  ", m.warning, m.width),
		lipgloss.JoinHorizontal(lipgloss.Top, accentStyle.Render("❯ "), m.wrappedSubject()),
		hanging("  ", i18n.T("ui.shared.confirmation.target", m.expected), m.width),
	}, "\n")
}

func (m ConfirmationModel) wrappedSubject() string {
	if m.width <= 2 {
		return m.subject
	}
	return ansi.Hardwrap(m.subject, m.width-2, true)
}

var accentStyle = lipgloss.NewStyle().Foreground(theme.Accent)

// content also returns the row of the input so the cursor can be placed on it.
func (m ConfirmationModel) content() (string, int) {
	prompt, help := i18n.T("ui.shared.confirmation.prompt_typed"), i18n.T("ui.rich.confirmation.help_typed")
	if m.mouse {
		prompt, help = i18n.T("ui.shared.confirmation.prompt"), i18n.T("ui.rich.confirmation.help")
	}
	parts := []string{m.beforeChoices()}
	for _, row := range m.choiceRows() {
		parts = append(parts, strings.Repeat(" ", choiceIndent)+m.renderChoices(row))
	}
	parts = append(parts, hanging("  ", prompt, m.width))
	inputRow := lipgloss.Height(strings.Join(parts, "\n"))
	parts = append(parts, accentStyle.Render("┃ ")+m.input.View())
	if m.mismatch {
		parts = append(parts, lipgloss.NewStyle().Foreground(theme.Block).Bold(true).
			Render(hanging("  ", i18n.T("ui.shared.confirmation.mismatch"), m.width)))
	}
	parts = append(parts, lipgloss.NewStyle().Foreground(theme.Muted).Render(wrap(help, m.width)))
	return strings.Join(parts, "\n"), inputRow
}

func (m ConfirmationModel) View() tea.View {
	content, inputRow := m.content()
	view := screenView(content, m.mouse)
	view.Cursor = inputCursor(m.input, 2, inputRow)
	return view
}

func (m ConfirmationModel) renderChoices(choices []string) string {
	buttons := make([]string, len(choices))
	for index, choice := range choices {
		style := lipgloss.NewStyle()
		if choice == m.expected {
			style = accentStyle
		}
		buttons[index] = style.Render("[" + choice + "]")
	}
	return strings.Join(buttons, strings.Repeat(" ", choiceGap))
}
