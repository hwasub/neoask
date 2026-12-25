package screens

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func viewText(model tea.Model) string { return ansi.Strip(model.View().Content) }

// Input methods draw the syllable being composed at the terminal cursor, so it
// has to sit right after the text that was typed.
func TestTextCursorFollowsWideText(t *testing.T) {
	confirmation := NewConfirmationModel("위험한 명령입니다", strings.Repeat("되돌릴 수 없습니다. ", 5), "rm -rf ./build", "41", []string{"18", "41", "76"})
	for name, model := range map[string]tea.Model{
		"text":         NewTextInputModel("", strings.Repeat("질문을 입력하세요 ", 4), "설명", "", "보내기", false),
		"confirmation": confirmation,
		"placeholder":  NewPlaceholderFormModel("", []PlaceholderField{{Name: "DIR", Description: "대상 폴더"}}),
	} {
		t.Run(name, func(t *testing.T) {
			model, _ := model.Update(tea.WindowSizeMsg{Width: 40, Height: 24})
			for _, typed := range []string{"한", "글", "a"} {
				model, _ = model.Update(tea.KeyPressMsg{Text: typed})
			}
			cursor := model.View().Cursor
			require.NotNil(t, cursor)
			line := strings.Split(viewText(model), "\n")[cursor.Y]
			before := ansi.Truncate(line, cursor.X, "")
			require.True(t, strings.HasSuffix(before, "한글a"), "%q", before)
		})
	}
}

func TestLongInputKeepsTheCursorInsideTheWindow(t *testing.T) {
	model := tea.Model(NewTextInputModel("", "Edit", "", strings.Repeat("한글 abc ", 20)+"끝", "Submit", false))
	model, _ = model.Update(tea.WindowSizeMsg{Width: 30, Height: 10})
	view := model.View()
	require.NotNil(t, view.Cursor)
	require.Less(t, view.Cursor.X, 30)
	require.Contains(t, viewText(model), "끝")
	for _, line := range strings.Split(viewText(model), "\n") {
		require.LessOrEqual(t, ansi.StringWidth(line), 30)
	}
}

func TestOnlyMousePromptsUseTheAlternateScreen(t *testing.T) {
	choice := NewChoiceModel("", "Next", []Choice{{Label: "Run"}})
	require.False(t, choice.View().AltScreen)
	require.Equal(t, tea.MouseModeNone, choice.View().MouseMode)
	require.True(t, choice.WithMouse(true).View().AltScreen)
	require.Equal(t, tea.MouseModeAllMotion, choice.WithMouse(true).View().MouseMode)
}
