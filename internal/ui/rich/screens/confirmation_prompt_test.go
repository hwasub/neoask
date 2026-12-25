package screens

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/i18n"
)

func TestConfirmationPromptRequiresExactNumber(t *testing.T) {
	model := NewConfirmationModel("Confirm", "Warning", "rm -rf /tmp/example", "41", []string{"18", "41", "76"})
	tm := teatest.NewTestModel(t, model, teatest.WithInitialTermSize(80, 24))
	tm.Type("wrong")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	tm.Type("41")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	tm.WaitFinished(t, teatest.WithFinalTimeout(2*time.Second))

	final := tm.FinalModel(t, teatest.WithFinalTimeout(time.Second)).(ConfirmationModel)
	require.True(t, final.Confirmed())
	require.False(t, final.Cancelled())
	require.False(t, final.Clicked())
}

func TestConfirmationPromptEscReturnsWithoutConfirmation(t *testing.T) {
	model := NewConfirmationModel("Confirm", "Warning", "rm -rf /tmp/example", "41", []string{"18", "41", "76"})
	tm := teatest.NewTestModel(t, model, teatest.WithInitialTermSize(80, 24))
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEsc})
	tm.WaitFinished(t, teatest.WithFinalTimeout(time.Second))

	final := tm.FinalModel(t, teatest.WithFinalTimeout(time.Second)).(ConfirmationModel)
	require.False(t, final.Confirmed())
	require.True(t, final.Cancelled())
}

func TestConfirmationPromptCorrectMouseClickConfirms(t *testing.T) {
	model := NewConfirmationModel("Confirm", "Warning", "rm -rf /tmp/example", "41", []string{"18", "41", "76"})
	updated, cmd := model.Update(tea.MouseClickMsg{X: 10, Y: 4, Button: tea.MouseLeft})
	final := updated.(ConfirmationModel)

	require.True(t, final.Confirmed())
	require.True(t, final.Clicked())
	require.NotNil(t, cmd)
}

func TestConfirmationPromptWrongMouseClickStaysOpen(t *testing.T) {
	model := NewConfirmationModel("Confirm", "Warning", "rm -rf /tmp/example", "41", []string{"18", "41", "76"})
	updated, cmd := model.Update(tea.MouseClickMsg{X: 3, Y: 4, Button: tea.MouseLeft})
	final := updated.(ConfirmationModel)

	require.False(t, final.Confirmed())
	require.False(t, final.Clicked())
	require.Nil(t, cmd)
	require.Contains(t, viewText(final), "did not match")
}

func TestConfirmationPromptHidesMouseHelpWhenDisabled(t *testing.T) {
	model := NewConfirmationModel("Confirm", "Warning", "rm -rf /tmp/example", "41", []string{"18", "41", "76"}).
		WithMouse(false)
	require.Contains(t, viewText(model), "Type + Enter · Esc Go back")
	require.NotContains(t, viewText(model), "click")
}

func TestConfirmationClicksTrackWrappedCommand(t *testing.T) {
	model := NewConfirmationModel("Confirm", "Warning", "ls -d ./ ./ ./ ./ ./ ./ ./ END", "41", []string{"18", "41", "76"})
	sized, _ := model.Update(tea.WindowSizeMsg{Width: 24, Height: 16})
	require.Contains(t, viewText(sized), "END")
	wrong, cmd := sized.Update(tea.MouseClickMsg{X: 10, Y: 4, Button: tea.MouseLeft})
	require.Nil(t, cmd)
	require.False(t, wrong.(ConfirmationModel).Confirmed())
	right, cmd := sized.Update(tea.MouseClickMsg{X: 10, Y: 5, Button: tea.MouseLeft})
	require.NotNil(t, cmd)
	require.True(t, right.(ConfirmationModel).Confirmed())
	off := sized.(ConfirmationModel).WithMouse(false)
	_, cmd = off.Update(tea.MouseClickMsg{X: 10, Y: 5, Button: tea.MouseLeft})
	require.Nil(t, cmd)
}

func TestConfirmationFitsNarrowWindows(t *testing.T) {
	require.NoError(t, i18n.Load("ko"))
	t.Cleanup(func() { require.NoError(t, i18n.Load("en")) })
	model := NewConfirmationModel(i18n.T("ui.shared.confirmation.heading"), i18n.T("ui.shared.confirmation.warning"),
		"rm -rf ./아주/긴/경로/build", "41", []string{"18", "41", "76"})
	for _, width := range []int{20, 24, 36, 46, 80} {
		sized, _ := model.Update(tea.WindowSizeMsg{Width: width, Height: 40})
		lines := strings.Split(viewText(sized), "\n")
		clicks := 0
		for y, line := range lines {
			require.LessOrEqual(t, ansi.StringWidth(line), width, line)
			before, _, found := strings.Cut(line, "[41]")
			if !found {
				continue
			}
			clicked, cmd := sized.Update(tea.MouseClickMsg{X: ansi.StringWidth(before) + 1, Y: y, Button: tea.MouseLeft})
			require.NotNil(t, cmd)
			require.True(t, clicked.(ConfirmationModel).Clicked())
			clicks++
		}
		require.Equal(t, 1, clicks)
		compact := strings.NewReplacer("\n", "", " ", "").Replace(viewText(sized))
		require.Contains(t, compact, strings.ReplaceAll(i18n.T("ui.shared.confirmation.warning"), " ", ""))
	}
}
