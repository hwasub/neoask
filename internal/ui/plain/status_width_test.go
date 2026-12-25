package plain

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
)

func TestStatusStaysOnOneRow(t *testing.T) {
	label := "안전 검사 중 · 스키마 오류로 재시도 · 12초"
	assert.Equal(t, label, fitStatus(label, 0), "unknown width keeps the label")
	assert.Equal(t, label, fitStatus(label, 80))
	short := fitStatus(label, 20)
	assert.LessOrEqual(t, ansi.StringWidth(short)+2, 19, "a space and a spinner cell follow the label")
}
