package screens

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/require"
)

func TestConfirmationPromptRequiresExactPhrase(t *testing.T) {
	model := NewConfirmationModel("rm-rf")
	tm := teatest.NewTestModel(t, model, teatest.WithInitialTermSize(80, 24))
	tm.Type("wrong")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	tm.Type("rm-rf")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	tm.WaitFinished(t, teatest.WithFinalTimeout(2*time.Second))

	final := tm.FinalModel(t, teatest.WithFinalTimeout(time.Second)).(ConfirmationModel)
	require.True(t, final.Confirmed())
	require.False(t, final.Cancelled())
}

func TestConfirmationPromptEscReturnsWithoutConfirmation(t *testing.T) {
	model := NewConfirmationModel("run-high-risk")
	tm := teatest.NewTestModel(t, model, teatest.WithInitialTermSize(80, 24))
	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	tm.WaitFinished(t, teatest.WithFinalTimeout(time.Second))

	final := tm.FinalModel(t, teatest.WithFinalTimeout(time.Second)).(ConfirmationModel)
	require.False(t, final.Confirmed())
	require.True(t, final.Cancelled())
}
