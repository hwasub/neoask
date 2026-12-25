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
	scroll    int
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
		m.scroll = min(m.scroll, m.layout().info.last)
		return m, nil
	}
	if mouse, ok := msg.(tea.MouseMsg); ok {
		if wheel, ok := mouse.(tea.MouseWheelMsg); ok && m.mouse {
			switch wheel.Button {
			case tea.MouseWheelUp:
				m.scroll = m.layout().info.move(m.scroll, -3)
			case tea.MouseWheelDown:
				m.scroll = m.layout().info.move(m.scroll, 3)
			}
			return m, nil
		}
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
		case "pgup", "pgdown":
			info := m.layout().info
			delta := info.page
			if key.String() == "pgup" {
				delta = -delta
			}
			m.scroll = info.move(m.scroll, delta)
			return m, nil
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
	layout := m.layout()
	y -= layout.buttonRow
	for row, choices := range layout.buttons {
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

func (m ConfirmationModel) wrappedSubject() string {
	if m.width <= 2 {
		return m.subject
	}
	return ansi.Hardwrap(m.subject, m.width-2, true)
}

var accentStyle = lipgloss.NewStyle().Foreground(theme.Accent)

type confirmationLayout struct {
	info                viewport
	lines               []string
	buttons             [][]string
	buttonRow, inputRow int
}

func (m ConfirmationModel) layout() confirmationLayout {
	prompt, help := i18n.T("ui.shared.confirmation.prompt_typed"), i18n.T("ui.rich.confirmation.help_typed")
	if m.mouse {
		prompt, help = i18n.T("ui.shared.confirmation.prompt"), i18n.T("ui.rich.confirmation.help")
	}
	heading := lipgloss.NewStyle().Foreground(theme.Block).Bold(true).Render(hanging("■ ", m.heading, m.width))
	warning := hanging("  ", m.warning, m.width)
	subject := lipgloss.JoinHorizontal(lipgloss.Top, accentStyle.Render("❯ "), m.wrappedSubject())
	target := linesOf(hanging("  ", i18n.T("ui.shared.confirmation.target", m.expected), m.width))
	buttons := m.choiceRows()
	limit := availableRows(m.height, m.mouse)
	if len(target) >= limit {
		target = []string{accentStyle.Render("<" + m.expected + ">")}
	}
	room := limit - len(target) - 1
	if room <= len(buttons) || (m.width > 0 && m.width < choiceIndent+4) {
		buttons = nil
		prompt, help = i18n.T("ui.shared.confirmation.prompt_typed"), i18n.T("ui.rich.confirmation.help_typed")
	}
	room -= len(buttons)
	description := linesOf(strings.Join([]string{heading, warning, subject}, "\n"))
	notice := linesOf(hanging("  ", prompt, m.width))
	if len(description)+len(notice) > room {
		notice = nil
	}
	// Keep the number buttons stationary after a wrong click.
	infoRoom := min(len(description), max(1, room-max(1, len(notice))))
	pinned := 0
	if len(description) > infoRoom {
		description = linesOf(strings.Join([]string{subject, heading, warning}, "\n"))
		pinned = lipgloss.Height(subject)
	}
	info := scrollRows(description, pinned, min(room, infoRoom), m.scroll, m.width, m.mouse)
	if m.mismatch {
		message := hanging("  ", i18n.T("ui.shared.confirmation.mismatch"), m.width)
		if lipgloss.Height(message) > room-len(info.lines) {
			message = i18n.T("ui.rich.confirmation.mismatch_short")
		}
		notice = linesOf(lipgloss.NewStyle().Foreground(theme.Block).Bold(true).Render(message))
		notice = notice[:min(len(notice), max(0, room-len(info.lines)))]
	}
	lines := append(info.lines, target...)
	buttonRow := len(lines)
	for _, row := range buttons {
		lines = append(lines, strings.Repeat(" ", choiceIndent)+m.renderChoices(row))
	}
	lines = append(lines, notice...)
	inputRow := len(lines)
	lines = append(lines, accentStyle.Render("┃ ")+m.input.View())
	footer := linesOf(lipgloss.NewStyle().Foreground(theme.Muted).Render(wrap(help, m.width)))
	if len(lines)+len(footer) <= limit {
		lines = append(lines, footer...)
	}
	return confirmationLayout{info, lines, buttons, buttonRow, inputRow}
}

func (m ConfirmationModel) View() tea.View {
	layout := m.layout()
	view := screenView(strings.Join(layout.lines, "\n"), m.mouse)
	view.Cursor = inputCursor(m.input, 2, layout.inputRow)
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
