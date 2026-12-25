package screens

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"
	"github.com/stretchr/testify/require"
)

// TUI8: placeholder form with 3 fields advances on enter, completes.
func TestPlaceholderFormAdvancesAndCompletes(t *testing.T) {
	t.Parallel()
	fields := []PlaceholderField{
		{Name: "REPO", Description: "git url"},
		{Name: "BRANCH", Description: "branch"},
		{Name: "TARGET", Description: "dest dir"},
	}
	model := NewPlaceholderFormModel("", fields)
	tm := teatest.NewTestModel(t, model, teatest.WithInitialTermSize(120, 40))

	tm.Type("https://github.com/x/y")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	tm.Type("main")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	tm.Type("./out")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	tm.WaitFinished(t, teatest.WithFinalTimeout(2*time.Second))

	final := tm.FinalModel(t, teatest.WithFinalTimeout(time.Second)).(PlaceholderFormModel)
	require.False(t, final.Cancelled())
	values := final.Values()
	require.Equal(t, "https://github.com/x/y", values["REPO"])
	require.Equal(t, "main", values["BRANCH"])
	require.Equal(t, "./out", values["TARGET"])
}

// allFieldsFilled is the predicate Update relies on to decide when the
// "All values are required" banner can be retracted. Verify it doesn't
// short-circuit on the focused field alone — the previous behaviour cleared
// the banner the moment a single character was typed in the active field.
func TestPlaceholderForm_AllFieldsFilledRespectsAllInputs(t *testing.T) {
	fields := []PlaceholderField{{Name: "A"}, {Name: "B"}}
	m := NewPlaceholderFormModel("", fields)
	require.False(t, m.allFieldsFilled(), "empty form must not be considered filled")

	m.inputs[0].SetValue("a")
	require.False(t, m.allFieldsFilled(), "one filled field is not enough")

	m.inputs[1].SetValue("b")
	require.True(t, m.allFieldsFilled(), "all fields filled should report true")

	// Whitespace-only counts as empty (matches Update's strings.TrimSpace check).
	m.inputs[0].SetValue("   ")
	require.False(t, m.allFieldsFilled(), "whitespace-only must be treated as empty")
}

// Submitting on the last field while one earlier field is empty should
// re-focus the missing field and surface the error message.
func TestPlaceholderFormMissingValueShowsError(t *testing.T) {
	t.Parallel()
	fields := []PlaceholderField{
		{Name: "A"},
		{Name: "B"},
	}
	model := NewPlaceholderFormModel("", fields)
	tm := teatest.NewTestModel(t, model, teatest.WithInitialTermSize(120, 40))

	// Skip A (empty), advance to B, fill B, hit enter.
	tm.Send(tea.KeyPressMsg{Code: tea.KeyTab})
	tm.Type("only-b")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	// Should NOT have completed yet; A is missing. Now type A and submit.
	// Note: focus is now on field A (index 0) due to validation logic.
	tm.Type("now-a")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	tm.Type("") // already on B
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	tm.WaitFinished(t, teatest.WithFinalTimeout(2*time.Second))

	final := tm.FinalModel(t, teatest.WithFinalTimeout(time.Second)).(PlaceholderFormModel)
	require.False(t, final.Cancelled())
	values := final.Values()
	require.Equal(t, "now-a", values["A"])
	require.Equal(t, "only-b", values["B"])
}
