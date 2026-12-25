package decision

import "strings"

const (
	hangulJamo = "ㅂㅈㄷㄱㅅㅛㅕㅑㅐㅔㅁㄴㅇㄹㅎㅗㅓㅏㅣㅋㅌㅊㅍㅠㅜㅡㅃㅉㄸㄲㅆㅒㅖ"
	latinKeys  = "qwertyuiopasdfghjklzxcvbnmqwertop"
)

var latinByJamo = func() map[rune]rune {
	keys := make(map[rune]rune, len(latinKeys))
	latin := []rune(latinKeys)
	for i, jamo := range []rune(hangulJamo) {
		keys[jamo] = latin[i]
	}
	return keys
}()

// LatinKeys returns the lowercase Latin letters behind text typed while a
// Korean 2-set or full-width input method is active, so "ㅂ" still means "q".
// Other runes are kept as they are.
func LatinKeys(text string) string {
	return strings.Map(func(r rune) rune {
		if latin, ok := latinByJamo[r]; ok {
			return latin
		}
		if r >= '！' && r <= '～' {
			return r - '！' + '!'
		}
		return r
	}, strings.ToLower(text))
}
