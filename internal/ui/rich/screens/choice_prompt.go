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

type ChoiceHeader struct {
	Summary, Body, Details string
}

// ChoiceModel is the bubbletea model for a discrete-decision prompt.
//
// The model exposes its result via the SelectedIndex / Cancelled fields after
// tea.Program.Run returns.
type ChoiceModel struct {
	header      ChoiceHeader
	menuStart   int
	title       string
	choices     []Choice
	cursor      int
	selected    int
	done        bool
	cancel      bool
	help        string
	showDetails bool
	width       int
	height      int
	layout      func(int) ChoiceHeader
	scroll      int
	armed       int
	unknownKey  string
	mouse       bool
}

func (m ChoiceModel) WithMouse(enabled bool) ChoiceModel {
	m.mouse = enabled
	return m
}

func (m ChoiceModel) WithLayout(width int, layout func(int) ChoiceHeader) ChoiceModel {
	m.width = width
	m.layout = layout
	m.header = layout(width)
	if m.header.Details != "" {
		return m.WithDetails(m.header.Details)
	}
	return m
}

func (m ChoiceModel) WithDetails(details string) ChoiceModel {
	m.header.Details = details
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
		header:  ChoiceHeader{Body: header},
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
				m.header = m.layout(size.Width)
				m.scroll = 0
				if m.showDetails {
					m.scroll = m.frame().detailsStart
				}
			}
		}
		frame := m.frame()
		m.menuStart = frame.first
		m.scroll = min(m.scroll, frame.top.last)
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
		m.fitMenu()
		return m, nil
	case "down", "right", "tab", "j":
		m.armed = -1
		m.cursor = (m.cursor + 1) % len(m.choices)
		m.fitMenu()
		return m, nil
	case "pgup", "ctrl+u":
		v := m.frame().top
		m.scroll = v.move(m.scroll, -v.page)
		return m, nil
	case "pgdown", "ctrl+d":
		v := m.frame().top
		m.scroll = v.move(m.scroll, v.page)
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
		if m.header.Details != "" {
			m.toggleDetails()
			return m, nil
		}
	}
	for i, c := range m.choices {
		if c.Hotkey != "" && c.Hotkey == name {
			m.cursor = i
			m.fitMenu()
			m.armed = -1
			return m, nil
		}
	}
	if key.Text != "" {
		m.armed = -1
		m.unknownKey = ansi.Truncate(key.Text, 8, "…")
		m.fitMenu()
	}
	return m, nil
}

func (m ChoiceModel) updateMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	mouse := msg.Mouse()
	if !m.mouse {
		return m, nil
	}
	switch msg.(type) {
	case tea.MouseWheelMsg:
		v := m.frame().top
		switch mouse.Button {
		case tea.MouseWheelUp:
			m.scroll = v.move(m.scroll, -3)
		case tea.MouseWheelDown:
			m.scroll = v.move(m.scroll, 3)
		}
	case tea.MouseMotionMsg:
		if index, found := m.frame().choiceAt(mouse.X, mouse.Y); found {
			if m.cursor != index {
				m.armed = -1
			}
			m.cursor = index
		}
	case tea.MouseClickMsg:
		if mouse.Button != tea.MouseLeft {
			break
		}
		frame := m.frame()
		m.unknownKey = ""
		if m.header.Details != "" && frame.detailToggleAt(mouse.X, mouse.Y) {
			m.toggleDetails()
			break
		}
		index, found := frame.choiceAt(mouse.X, mouse.Y)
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

type choiceRow struct {
	text                                  string
	index, tagWidth, labelStart, labelEnd int
}

type choiceFrame struct {
	top          viewport
	above        []string
	menu         []choiceRow
	first        int
	detailsStart int
	help         bool
}

func (f choiceFrame) choiceAt(x, y int) (int, bool) {
	row := y - len(f.above)
	if row < 0 || row >= len(f.menu) {
		return 0, false
	}
	r := f.menu[row]
	return r.index, (x >= choiceMarkerWidth && x < choiceMarkerWidth+r.tagWidth) || (x >= r.labelStart && x < r.labelEnd)
}

func (f choiceFrame) detailToggleAt(x, y int) bool {
	hint := i18n.T("ui.rich.detail.hint")
	return y >= 0 && y < len(f.top.lines) && strings.TrimSpace(ansi.Strip(f.top.lines[y])) == hint && x >= 0 && x < lipgloss.Width(hint)
}

func (m *ChoiceModel) toggleDetails() {
	m.armed = -1
	m.showDetails = !m.showDetails
	if m.showDetails {
		m.scroll = m.frame().detailsStart
	} else {
		m.scroll = 0
	}
}

func (m ChoiceModel) frame() choiceFrame {
	summary := linesOf(wrap(m.header.Summary, m.width))
	lines := append(summary, linesOf(wrap(m.header.Body, m.width))...)
	detailsStart := len(lines)
	if m.showDetails {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		detailsStart = len(lines)
		lines = append(lines, linesOf(wrap(m.header.Details, m.width))...)
	}
	var rows []choiceRow
	var focus int
	for i := range m.choices {
		if i == m.cursor {
			focus = len(rows)
		}
		rows = append(rows, m.choiceRows(i)...)
	}
	limit := availableRows(m.height, m.mouse)
	title := linesOf(lipgloss.NewStyle().Bold(true).Render(m.titleBlock()))
	// Reserve the verdict and command plus a scrollable line and its position.
	minTop := min(len(lines), min(2, len(summary))+2)
	room := max(1, limit-minTop)
	help := room > len(rows) || (m.unknownKey != "" && room > 1)
	if help {
		room--
	}
	if len(title)+len(rows) > room {
		title = nil
	}
	room -= len(title)
	count := min(len(rows), room)
	first := min(max(m.menuStart, focus-count+1), focus, len(rows)-count)
	space := limit - count - len(title)
	if help {
		space--
	}
	gap := len(lines) > 0 && space > minTop
	if gap {
		space--
	}
	top := scrollRows(lines, len(summary), space, m.scroll, m.width, m.mouse)
	above := top.lines
	if gap {
		above = append(above, "")
	}
	above = append(above, title...)
	return choiceFrame{
		top: top, above: above, menu: rows[first : first+count], first: first, help: help,
		detailsStart: min(top.last, detailsStart-top.pinned),
	}
}

func (m *ChoiceModel) fitMenu() { m.menuStart = m.frame().first }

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

func (m ChoiceModel) choiceRows(index int) []choiceRow {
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
	rows := make([]choiceRow, len(lines))
	for i, line := range lines {
		rows[i] = choiceRow{index: index, labelStart: len(indent), labelEnd: len(indent) + lipgloss.Width(line)}
		lines[i] = style.Render(line)
		if i > 0 {
			lines[i] = indent + lines[i]
		}
	}
	rows[0].tagWidth = max(0, lipgloss.Width(tag)-1)
	lines[0] = marker + lipgloss.NewStyle().Foreground(theme.Accent).Render(tag) + lines[0]

	hint := choice.Hint
	if index == m.armed {
		hint = i18n.T("ui.rich.choice.click_again")
	}
	if hint != "" {
		last := len(lines) - 1
		// The hint never adds a row: a second click must land where the first did.
		if m.width <= 0 || rows[last].labelEnd+2 < m.width {
			lines[last] += lipgloss.NewStyle().Foreground(theme.Muted).Render("  " + hint)
			if m.width > 0 {
				lines[last] = ansi.Truncate(lines[last], m.width, "…")
			}
		}
	}
	for i := range rows {
		rows[i].text = lines[i]
	}
	return rows
}

func (m ChoiceModel) helpLine(scrollable bool) string {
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
	if scrollable {
		help += " · " + i18n.T("ui.rich.help.scroll")
	}
	if m.width > 0 && lipgloss.Width(help) > m.width {
		help = i18n.T("ui.rich.help.compact")
		if m.header.Details != "" {
			help += " · " + i18n.T("ui.rich.detail.hint")
		}
		if scrollable {
			help += " · PgUp/PgDn"
		}
		if lipgloss.Width(help) > m.width {
			help = ansi.Truncate(i18n.T("ui.rich.help.keys"), m.width, "…")
		}
	}
	return lipgloss.NewStyle().Foreground(theme.Muted).Render(help)
}

func (m ChoiceModel) View() tea.View {
	f := m.frame()
	lines := f.above
	for _, r := range f.menu {
		lines = append(lines, r.text)
	}
	if f.help {
		lines = append(lines, m.helpLine(f.top.last > 0))
	}
	return screenView(strings.Join(lines, "\n"), m.mouse)
}
