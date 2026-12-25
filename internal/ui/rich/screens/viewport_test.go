package screens

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/i18n"
)

var windowSizes = []tea.WindowSizeMsg{
	{Width: 120, Height: 40}, {Width: 80, Height: 24}, {Width: 80, Height: 11},
	{Width: 60, Height: 16}, {Width: 40, Height: 10}, {Width: 40, Height: 8},
	{Width: 20, Height: 8}, {Width: 80, Height: 24},
}

func visibleLines(t *testing.T, m tea.Model, size tea.WindowSizeMsg) []string {
	t.Helper()
	view := m.View()
	lines := strings.Split(ansi.Strip(view.Content), "\n")
	require.LessOrEqual(t, len(lines), size.Height, "%+v\n%s", size, view.Content)
	for _, line := range lines {
		require.LessOrEqual(t, ansi.StringWidth(line), size.Width, "%+v %q", size, line)
	}
	if c := view.Cursor; c != nil {
		require.GreaterOrEqual(t, c.Y, 0)
		require.Less(t, c.Y, len(lines))
		require.Less(t, c.X, size.Width)
	}
	return lines
}

func TestConfirmationOnlyAcceptsVisibleTargetAfterResize(t *testing.T) {
	t.Cleanup(func() { require.NoError(t, i18n.Load("en")) })
	for _, locale := range []string{"en", "ko", "ja"} {
		require.NoError(t, i18n.Load(locale))
		for _, mouse := range []bool{true, false} {
			var model tea.Model = NewConfirmationModel(
				i18n.T("ui.shared.confirmation.heading"), i18n.T("ui.shared.confirmation.warning"),
				"git status", "41", []string{"18", "41", "76"},
			).WithMouse(mouse)
			for _, size := range windowSizes {
				model, _ = model.Update(size)
				lines := visibleLines(t, model, size)
				require.Contains(t, lines[model.View().Cursor.Y], "┃")
				found := false
				for y, line := range lines {
					before, _, button := strings.Cut(line, "[41]")
					found = found || button
					start := ansi.StringWidth(before)
					for _, x := range []int{3, 10, 17, start - 1, start, start + 3, start + 4} {
						if x < 0 || x >= size.Width {
							continue
						}
						clicked, cmd := model.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
						want := mouse && button && x >= start && x < start+4
						require.Equal(t, want, clicked.(ConfirmationModel).Confirmed(), "%s %+v (%d,%d) %q", locale, size, x, y, line)
						require.Equal(t, want, cmd != nil)
					}
				}
				require.True(t, found)
			}
		}
	}
}

func TestMenuHitAreasFollowVisibleRows(t *testing.T) {
	choices := []Choice{
		{Label: "실행", Hotkey: "r"}, {Label: "수정", Hotkey: "e"}, {Label: "대안", Hotkey: "s"},
		{Label: "질문", Hotkey: "f"}, {Label: "복사", Hotkey: "c"}, {Label: "취소", Hotkey: "q"},
	}
	for _, mouse := range []bool{true, false} {
		var model tea.Model = NewChoiceModel("", "다음 작업", choices).WithMouse(mouse).WithLayout(80, func(int) ChoiceHeader {
			return ChoiceHeader{Summary: "git status\n허용", Body: strings.Repeat("설명\n", 8) + "마지막", Details: "상세"}
		})
		for _, size := range windowSizes {
			model, _ = model.Update(size)
			model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
			for index, c := range choices {
				lines := visibleLines(t, model, size)
				require.Contains(t, lines[0], "git status")
				require.Contains(t, lines[1], "허용")
				require.Contains(t, strings.Join(lines, "\n"), "❯ ["+c.Hotkey+"]")
				for y, line := range lines {
					clicked, cmd := model.Update(tea.MouseClickMsg{X: 7, Y: y, Button: tea.MouseLeft})
					want := -1
					for i, choice := range choices {
						if mouse && strings.Contains(line, "["+choice.Hotkey+"]") {
							want = i
						}
					}
					if want < 0 {
						require.Nil(t, cmd, line)
						continue
					}
					require.NotNil(t, cmd, line)
					require.Equal(t, want, clicked.(ChoiceModel).SelectedIndex(), line)
				}
				model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyDown})
				require.Equal(t, (index+1)%len(choices), model.(ChoiceModel).cursor)
			}
		}
	}
}

func TestInputViewportFollowsFocus(t *testing.T) {
	fields := []PlaceholderField{}
	for _, name := range []string{"A", "B", "C", "D", "E", "F", "G", "H"} {
		fields = append(fields, PlaceholderField{Name: name, Description: "대상 경로", Default: "한글" + name})
	}
	var model tea.Model = NewPlaceholderFormModel("", fields)
	for i, size := range windowSizes {
		model, _ = model.Update(size)
		lines := visibleLines(t, model, size)
		cursor := model.View().Cursor
		require.Contains(t, lines[cursor.Y], fields[i].Default)
		require.Contains(t, strings.Join(lines, "\n"), "<"+fields[i].Name+">")
		require.Equal(t, inputBoxInset+ansi.StringWidth(fields[i].Default), cursor.X)
		model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	}
}

func TestLongPromptCanBeReadWithoutLosingInput(t *testing.T) {
	size := tea.WindowSizeMsg{Width: 40, Height: 8}
	for _, initial := range []tea.Model{
		NewTextInputModel("", strings.Repeat("질문 ", 100)+"END", "", "", "전송", false),
		NewConfirmationModel("위험", "주의", strings.Repeat("a", 400)+"END", "41", []string{"18", "41", "76"}),
	} {
		model, _ := initial.Update(size)
		model, _ = model.Update(tea.KeyPressMsg{Text: "한글"})
		var seenEnd bool
		for range 15 {
			lines := visibleLines(t, model, size)
			require.Contains(t, lines[model.View().Cursor.Y], "한글")
			seenEnd = seenEnd || strings.Contains(strings.Join(lines, "\n"), "END")
			model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
		}
		require.True(t, seenEnd)
	}
}

func TestWrongClickKeepsButtonsInPlace(t *testing.T) {
	for _, size := range windowSizes {
		initial := NewConfirmationModel("Confirm", "Warning", strings.Repeat("git status ", 40), "41", []string{"18", "41", "76"})
		model, _ := initial.Update(size)
		for y, line := range visibleLines(t, model, size) {
			if !strings.Contains(line, "[18]") {
				continue
			}
			wrong, cmd := model.Update(tea.MouseClickMsg{X: 3, Y: y, Button: tea.MouseLeft})
			require.Nil(t, cmd)
			require.Contains(t, visibleLines(t, wrong, size)[y], "[18]")
			repeated, cmd := wrong.Update(tea.MouseClickMsg{X: 3, Y: y, Button: tea.MouseLeft})
			require.Nil(t, cmd)
			require.False(t, repeated.(ConfirmationModel).Confirmed())
		}
	}
}

func TestNoticeDoesNotChangeWhichActionGetsClicked(t *testing.T) {
	model := NewChoiceModel("", "Next", []Choice{
		{Label: "Run", Hotkey: "r"}, {Label: "Edit", Hotkey: "e"}, {Label: "Cancel", Hotkey: "q"},
	}).WithMouse(true).WithCursor(2)
	sized, _ := model.Update(tea.WindowSizeMsg{Width: 40, Height: 3})
	notice, _ := sized.Update(tea.KeyPressMsg{Text: "z"})
	lines := strings.Split(viewText(notice), "\n")
	require.Contains(t, lines[0], "[e]")
	notice, _ = notice.Update(tea.MouseMotionMsg{X: 3, Y: 0})
	require.Contains(t, strings.Split(viewText(notice), "\n")[0], "[e]")
	clicked, cmd := notice.Update(tea.MouseClickMsg{X: 3, Y: 0, Button: tea.MouseLeft})
	require.NotNil(t, cmd)
	require.Equal(t, 1, clicked.(ChoiceModel).SelectedIndex())
}
