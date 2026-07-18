package plain

import (
	"bufio"
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func wizardScanner(input string) *bufio.Scanner {
	return bufio.NewScanner(strings.NewReader(input))
}

func TestSelectOptionEnterKeepsDefault(t *testing.T) {
	var out bytes.Buffer
	idx := SelectOption(wizardScanner("\n"), &out, "Pick:", []string{"A", "B", "C"}, 2)
	assert.Equal(t, 2, idx)
	assert.Contains(t, out.String(), "[1-3, default = C]:")
	assert.Contains(t, out.String(), "  2) B")
}

func TestSelectOptionEOFKeepsDefault(t *testing.T) {
	var out bytes.Buffer
	idx := SelectOption(wizardScanner(""), &out, "Pick:", []string{"A", "B"}, 1)
	assert.Equal(t, 1, idx)
}

func TestSelectOptionRepromptsOnGarbage(t *testing.T) {
	var out bytes.Buffer
	idx := SelectOption(wizardScanner("nope\n9\n1\n"), &out, "Pick:", []string{"A", "B"}, 0)
	assert.Equal(t, 0, idx)
	assert.Equal(t, 2, strings.Count(out.String(), "Invalid selection."))
}

func TestConfirmYesNo(t *testing.T) {
	var out bytes.Buffer
	assert.False(t, ConfirmYesNo(wizardScanner("\n"), &out, "Validate?", false))
	assert.True(t, ConfirmYesNo(wizardScanner("\n"), &out, "Validate?", true))
	assert.True(t, ConfirmYesNo(wizardScanner("y\n"), &out, "Validate?", false))
	assert.True(t, ConfirmYesNo(wizardScanner("YES\n"), &out, "Validate?", false))
	assert.False(t, ConfirmYesNo(wizardScanner("no\n"), &out, "Validate?", true))
	assert.False(t, ConfirmYesNo(wizardScanner(""), &out, "Validate?", false))
}

func TestConfirmYesNoRepromptsOnGarbage(t *testing.T) {
	var out bytes.Buffer
	assert.True(t, ConfirmYesNo(wizardScanner("maybe\ny\n"), &out, "Validate?", false))
	assert.Contains(t, out.String(), "Invalid selection.")
	assert.Contains(t, out.String(), "[y/N]")
}
