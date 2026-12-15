// Package screens defines the bubbletea sub-models that back individual
// rich-UI prompts. Each screen is short-lived: a fresh tea.Program is
// started for each call to PromptIO.<method>, runs to user response, and
// terminates.
//
// All visible labels resolve via internal/i18n.
package screens

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/ui/rich/theme"
)

// Choice is a single selectable option presented to the user.
type Choice struct {
	Label        string
	Value        string
	Hotkey       string
	Hint         string
	Tone         string
	ConfirmClick bool
}

// ChoiceModel is the bubbletea model for a discrete-decision prompt.
//
// The model exposes its result via the SelectedIndex / Cancelled fields after
// tea.Program.Run returns.
type ChoiceModel struct {
	header      string
	title       string
	choices     []Choice
	cursor      int
	selected    int
	done        bool
	cancel      bool
	help        string
	details     string
	showDetails bool
	width       int
	height      int
	layout      func(int) (string, string)
	scroll      int
	armed       int
}

func (m ChoiceModel) WithLayout(width int, layout func(int) (string, string)) ChoiceModel {
	m.width = width
	m.layout = layout
	m.header, m.details = layout(width)
	if m.details != "" {
		return m.WithDetails(m.details)
	}
	return m
}

func (m ChoiceModel) WithDetails(details string) ChoiceModel {
	m.details = details
	m.help = i18n.T("ui.rich.help.choice_details")
	return m
}

func (m ChoiceModel) WithCursor(index int) ChoiceModel {
	if index >= 0 && index < len(m.choices) {
		m.cursor = index
	}
	return m
}

// NewChoiceModel builds a ChoiceModel.
//
// `header` is the pre-rendered banner string (proposal+safety pane); it is
// printed above the list. Pass "" to omit.
func NewChoiceModel(header, title string, choices []Choice) ChoiceModel {
	return ChoiceModel{
		header:  header,
		title:   title,
		choices: choices,
		help:    i18n.T("ui.rich.help.choice"),
		armed:   -1,
	}
}

func (m ChoiceModel) Init() tea.Cmd { return nil }

// SelectedIndex returns the user's chosen option after Run finishes.
func (m ChoiceModel) SelectedIndex() int { return m.selected }

// Cancelled reports whether the user pressed Esc / Ctrl+C.
func (m ChoiceModel) Cancelled() bool { return m.cancel }

func (m ChoiceModel) DetailsVisible() bool { return m.showDetails }

func (m ChoiceModel) ScrollOffset() int { return m.scroll }

func (m ChoiceModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.done {
		return m, tea.Quit
	}
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		m.armed = -1
		m.height = size.Height
		if size.Width != m.width && size.Width > 0 {
			m.width = size.Width
			if m.layout != nil {
				m.header, m.details = m.layout(size.Width)
				m.scroll = 0
				if m.showDetails {
					m.scroll = m.maxScroll()
				}
			}
		}
		m.clampScroll()
		return m, nil
	}
	if mouse, ok := msg.(tea.MouseMsg); ok {
		if m.height > 0 && m.height < len(m.choices)+6 {
			// Bubble Tea clips rows from the top when even the menu cannot fit.
			mouse.Y += max(0, lipgloss.Height(m.View())-m.height)
		}
		switch mouse.Button {
		case tea.MouseButtonWheelUp:
			m.scroll -= 3
			m.clampScroll()
			return m, nil
		case tea.MouseButtonWheelDown:
			m.scroll += 3
			m.clampScroll()
			return m, nil
		}
		if mouse.Action == tea.MouseActionMotion {
			if index, found := m.choiceAt(mouse.X, mouse.Y); found {
				if m.cursor != index {
					m.armed = -1
				}
				m.cursor = index
			}
			return m, nil
		}
		if mouse.Action == tea.MouseActionPress && mouse.Button == tea.MouseButtonLeft {
			if m.detailToggleAt(mouse.X, mouse.Y) {
				m.toggleDetails()
				return m, nil
			}
			if index, found := m.choiceAt(mouse.X, mouse.Y); found {
				m.cursor = index
				if m.choices[index].ConfirmClick && m.armed != index {
					m.armed = index
					return m, nil
				}
				m.selected = index
				m.done = true
				return m, tea.Quit
			}
			m.armed = -1
		}
		return m, nil
	}
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	switch keyMsg.String() {
	case "ctrl+c", "esc":
		m.cancel = true
		m.done = true
		return m, tea.Quit
	case "up", "left", "shift+tab", "k":
		m.armed = -1
		if m.cursor == 0 {
			m.cursor = len(m.choices) - 1
		} else {
			m.cursor--
		}
		return m, nil
	case "down", "right", "tab", "j":
		m.armed = -1
		m.cursor = (m.cursor + 1) % len(m.choices)
		return m, nil
	case "pgup", "ctrl+u":
		m.scroll -= max(1, m.topLimit()-1)
		m.clampScroll()
		return m, nil
	case "pgdown", "ctrl+d":
		m.scroll += max(1, m.topLimit()-1)
		m.clampScroll()
		return m, nil
	case "enter":
		m.selected = m.cursor
		m.done = true
		return m, tea.Quit
	case "d":
		if m.details != "" {
			m.toggleDetails()
			return m, nil
		}
	}
	// Hotkey jump.
	s := keyMsg.String()
	if len(s) == 1 {
		k := strings.ToLower(s)
		for i, c := range m.choices {
			if c.Hotkey != "" && c.Hotkey == k {
				m.cursor = i
				m.armed = -1
				return m, nil
			}
		}
	}
	return m, nil
}

func (m ChoiceModel) choiceAt(x, y int) (int, bool) {
	start := 1
	if top := m.visibleTop(); top != "" {
		start += lipgloss.Height(top) + 1
	}
	index := y - start
	if index < 0 || index >= len(m.choices) {
		return 0, false
	}
	choice := m.choices[index]
	x -= 2
	if x < 0 {
		return 0, false
	}
	if choice.Hotkey != "" {
		keyWidth := lipgloss.Width("[" + choice.Hotkey + "]")
		if x < keyWidth {
			return index, true
		}
		x -= keyWidth + 1
	}
	return index, x >= 0 && x < lipgloss.Width(choice.Label)
}

func (m ChoiceModel) detailToggleAt(x, y int) bool {
	top := m.visibleTop()
	if top == "" || y < 0 {
		return false
	}
	lines := strings.Split(top, "\n")
	hint := i18n.T("ui.rich.detail.hint")
	return m.details != "" && y < len(lines) && strings.Contains(lines[y], hint) && x >= 0 && x < lipgloss.Width(hint)
}

func (m *ChoiceModel) toggleDetails() {
	m.armed = -1
	m.showDetails = !m.showDetails
	if m.showDetails {
		m.scroll = m.maxScroll()
	} else {
		m.scroll = 0
	}
}

func (m ChoiceModel) topContent() string {
	parts := make([]string, 0, 3)
	if m.header != "" {
		parts = append(parts, m.header)
	}
	if m.showDetails {
		if len(parts) > 0 {
			parts = append(parts, "")
		}
		parts = append(parts, m.details)
	}
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}

func (m ChoiceModel) visibleTop() string {
	content := m.topContent()
	if content == "" || m.height <= 0 {
		return content
	}
	lines := strings.Split(content, "\n")
	limit := m.topLimit()
	if limit <= 0 || len(lines) <= limit {
		return content
	}
	contentRows := max(1, limit-1)
	start := min(m.scroll, max(0, len(lines)-contentRows))
	end := min(len(lines), start+contentRows)
	visible := append([]string(nil), lines[start:end]...)
	visible = append(visible, lipgloss.NewStyle().Foreground(theme.Muted).Render(
		i18n.T("ui.rich.scroll.position", start+1, end, len(lines)),
	))
	return strings.Join(visible, "\n")
}

func (m ChoiceModel) topLimit() int {
	return max(1, m.height-len(m.choices)-4)
}

func (m ChoiceModel) maxScroll() int {
	if m.height <= 0 {
		return 0
	}
	lines := strings.Split(m.topContent(), "\n")
	limit := m.topLimit()
	if len(lines) <= limit {
		return 0
	}
	return max(0, len(lines)-max(1, limit-1))
}

func (m *ChoiceModel) clampScroll() {
	m.scroll = min(max(0, m.scroll), m.maxScroll())
}

func (m ChoiceModel) View() string {
	parts := []string{}
	if top := m.visibleTop(); top != "" {
		parts = append(parts, top, "")
	}
	titleStyle := lipgloss.NewStyle().Foreground(theme.White).Bold(true)
	parts = append(parts, titleStyle.Render(m.title))
	for i, c := range m.choices {
		marker := "  "
		if i == m.cursor {
			marker = "❯ "
		}
		var line strings.Builder
		line.WriteString(marker)
		if c.Hotkey != "" {
			tag := lipgloss.NewStyle().Foreground(theme.Accent).Render("[" + c.Hotkey + "] ")
			line.WriteString(tag)
		}
		if i == m.cursor {
			line.WriteString(lipgloss.NewStyle().Foreground(theme.White).Bold(true).Render(c.Label))
		} else if c.Tone == "warn" {
			line.WriteString(lipgloss.NewStyle().Foreground(theme.Warn).Render(c.Label))
		} else if c.Tone == "block" {
			line.WriteString(lipgloss.NewStyle().Foreground(theme.Block).Render(c.Label))
		} else {
			line.WriteString(c.Label)
		}
		hint := c.Hint
		if i == m.armed {
			hint = i18n.T("ui.rich.choice.click_again")
		}
		if hint != "" {
			line.WriteString(lipgloss.NewStyle().Foreground(theme.Muted).Render("  " + hint))
		}
		parts = append(parts, line.String())
	}
	help := m.help
	if m.showDetails {
		help = i18n.T("ui.rich.help.choice_details_hide")
	}
	if m.maxScroll() > 0 {
		help += " · " + i18n.T("ui.rich.help.scroll")
	}
	if m.width > 0 && lipgloss.Width(help) > m.width {
		help = i18n.T("ui.rich.help.compact")
		if m.details != "" {
			help += " · " + i18n.T("ui.rich.detail.hint")
		}
		if m.maxScroll() > 0 {
			help += " · PgUp/PgDn"
		}
		if lipgloss.Width(help) > m.width {
			help = i18n.T("ui.rich.help.keys")
		}
	}
	parts = append(parts, lipgloss.NewStyle().Foreground(theme.Muted).Render(help))
	return lipgloss.JoinVertical(lipgloss.Left, parts...) + "\n"
}
