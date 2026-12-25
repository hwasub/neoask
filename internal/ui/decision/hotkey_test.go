package decision

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLatinKeysFollowsThePhysicalKey(t *testing.T) {
	for typed, want := range map[string]string{
		"ㅂ": "q", "ㅃ": "q", "ㄱ": "r", "ㄷ": "e", "ㅅ": "t", "ㅊ": "c", "ㅁ": "a", "ㅠ": "b",
		"ㄴ": "s", "ㄹ": "f", "ㅇ": "d", "ㅓ": "j", "ㅏ": "k", "ㅛ": "y", "ㅜ": "n", "ㅡ": "m",
		"Q": "q", "ｑ": "q", "Ｑ": "q", "１": "1", "esc": "esc", "바": "바",
	} {
		assert.Equal(t, want, LatinKeys(typed), typed)
	}
}
