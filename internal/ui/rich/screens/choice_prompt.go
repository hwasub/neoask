// Package screens defines the bubbletea sub-models that back individual
// rich-UI prompts. Each screen is short-lived: a fresh tea.Program is
// started for each call to PromptIO.<method>, runs to user response, and
// terminates.
//
// All visible labels resolve via internal/i18n.
package screens

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/ui/decision"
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
	unknownKey  string
	mouse       bool
}

func (m ChoiceModel) WithMouse(enabled bool) ChoiceModel {
	m.mouse = enabled
	return m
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
		return m.updateMouse(mouse)
	}
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	unknown := m.unknownKey
	m.unknownKey = ""
	name := decision.LatinKeys(key.String())
	switch name {
	case "ctrl+c", "esc":
		m.cancel = true
		m.done = true
		return m, tea.Quit
	case "up", "left", "shift+tab", "k":
		m.armed = -1
		m.cursor = (m.cursor + len(m.choices) - 1) % len(m.choices)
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
		// A letter that matched nothing was probably meant to move the cursor.
		// Accepting Enter right after it could run a command by mistake.
		if unknown != "" {
			return m, nil
		}
		m.selected = m.cursor
		m.done = true
		return m, tea.Quit
	case "d":
		if m.details != "" {
			m.toggleDetails()
			return m, nil
		}
	}
	for i, c := range m.choices {
		if c.Hotkey != "" && c.Hotkey == name {
			m.cursor = i
			m.armed = -1
			return m, nil
		}
	}
	if key.Text != "" {
		m.armed = -1
		m.unknownKey = ansi.Truncate(key.Text, 8, "…")
	}
	return m, nil
}

func (m ChoiceModel) updateMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	mouse := msg.Mouse()
	if m.height > 0 {
		// Bubble Tea clips rows from the top when even the menu cannot fit.
		mouse.Y += max(0, lipgloss.Height(m.content())+1-m.height)
	}
	switch msg.(type) {
	case tea.MouseWheelMsg:
		switch mouse.Button {
		case tea.MouseWheelUp:
			m.scroll -= 3
		case tea.MouseWheelDown:
			m.scroll += 3
		}
		m.clampScroll()
	case tea.MouseMotionMsg:
		if index, found := m.choiceAt(mouse.X, mouse.Y); found {
			if m.cursor != index {
				m.armed = -1
			}
			m.cursor = index
		}
	case tea.MouseClickMsg:
		if mouse.Button != tea.MouseLeft {
			break
		}
		m.unknownKey = ""
		if m.detailToggleAt(mouse.X, mouse.Y) {
			m.toggleDetails()
			break
		}
		index, found := m.choiceAt(mouse.X, mouse.Y)
		if !found {
			m.armed = -1
			break
		}
		m.cursor = index
		if m.choices[index].ConfirmClick && m.armed != index {
			m.armed = index
			break
		}
		m.selected = index
		m.done = true
		return m, tea.Quit
	}
	return m, nil
}

func (m ChoiceModel) choiceAt(x, y int) (int, bool) {
	row := y - lipgloss.Height(m.titleBlock())
	if top := m.visibleTop(); top != "" {
		row -= lipgloss.Height(top) + 1
	}
	if row < 0 {
		return 0, false
	}
	for index := range m.choices {
		label := strings.Split(m.choiceLabel(index), "\n")
		if row >= len(label) {
			row -= len(label)
			continue
		}
		x -= choiceMarkerWidth
		if tag := lipgloss.Width(m.hotkeyTag(index)); tag > 0 {
			if row == 0 && x >= 0 && x < tag-1 {
				return index, true
			}
			x -= tag
		}
		return index, x >= 0 && x < lipgloss.Width(label[row])
	}
	return 0, false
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
	menu := lipgloss.Height(m.titleBlock())
	for index := range m.choices {
		menu += lipgloss.Height(m.choiceLabel(index))
	}
	return max(1, m.height-menu-3)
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

const choiceMarkerWidth = 2

func (m ChoiceModel) titleBlock() string { return wrap(m.title, m.width) }

func (m ChoiceModel) hotkeyTag(index int) string {
	if hotkey := m.choices[index].Hotkey; hotkey != "" {
		return "[" + hotkey + "] "
	}
	return ""
}

// choiceLabel is the label wrapped to the space beside its marker and hotkey.
func (m ChoiceModel) choiceLabel(index int) string {
	label := m.choices[index].Label
	if m.width <= 0 {
		return label
	}
	return wrap(label, max(1, m.width-choiceMarkerWidth-lipgloss.Width(m.hotkeyTag(index))))
}

func (m ChoiceModel) choiceBlock(index int) string {
	choice := m.choices[index]
	marker := strings.Repeat(" ", choiceMarkerWidth)
	style := lipgloss.NewStyle()
	switch {
	case index == m.cursor:
		marker = lipgloss.NewStyle().Foreground(theme.Accent).Bold(true).Render("❯") + " "
		style = style.Bold(true)
	case choice.Tone == "warn":
		style = style.Foreground(theme.Warn)
	case choice.Tone == "block":
		style = style.Foreground(theme.Block)
	}
	tag := m.hotkeyTag(index)
	lines := strings.Split(m.choiceLabel(index), "\n")
	indent := strings.Repeat(" ", choiceMarkerWidth+lipgloss.Width(tag))
	for i, line := range lines {
		lines[i] = style.Render(line)
		if i > 0 {
			lines[i] = indent + lines[i]
		}
	}
	lines[0] = marker + lipgloss.NewStyle().Foreground(theme.Accent).Render(tag) + lines[0]

	hint := choice.Hint
	if index == m.armed {
		hint = i18n.T("ui.rich.choice.click_again")
	}
	if hint != "" {
		last := len(lines) - 1
		// The hint never adds a row: a second click must land where the first did.
		lines[last] += lipgloss.NewStyle().Foreground(theme.Muted).Render("  " + hint)
		if m.width > 0 {
			lines[last] = ansi.Truncate(lines[last], m.width, "…")
		}
	}
	return strings.Join(lines, "\n")
}

func (m ChoiceModel) helpLine() string {
	if m.unknownKey != "" {
		notice := i18n.T("ui.rich.choice.unknown_key", m.unknownKey)
		if m.width > 0 {
			notice = ansi.Truncate(notice, m.width, "…")
		}
		return lipgloss.NewStyle().Foreground(theme.Warn).Render(notice)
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
			help = ansi.Truncate(i18n.T("ui.rich.help.keys"), m.width, "…")
		}
	}
	return lipgloss.NewStyle().Foreground(theme.Muted).Render(help)
}

func (m ChoiceModel) content() string {
	parts := make([]string, 0, len(m.choices)+4)
	if top := m.visibleTop(); top != "" {
		parts = append(parts, top, "")
	}
	parts = append(parts, lipgloss.NewStyle().Bold(true).Render(m.titleBlock()))
	for i := range m.choices {
		parts = append(parts, m.choiceBlock(i))
	}
	parts = append(parts, m.helpLine())
	return strings.Join(parts, "\n")
}

func (m ChoiceModel) View() tea.View { return screenView(m.content(), m.mouse) }
