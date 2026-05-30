package safety

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	commentLineRE  = regexp.MustCompile(`^\s*#`)
	lineContinueRE = regexp.MustCompile(`\\\n`)
)

// NormalizeCommandForNative strips comment-only lines, collapses
// `\<newline>` continuations and whitespace runs, and trims the result.
func NormalizeCommandForNative(command string) string {
	lines := strings.Split(command, "\n")
	kept := lines[:0]
	for _, line := range lines {
		if commentLineRE.MatchString(line) {
			continue
		}
		kept = append(kept, line)
	}
	withoutComments := strings.Join(kept, "\n")
	deconcatenated := lineContinueRE.ReplaceAllString(withoutComments, " ")
	return strings.TrimSpace(collapseWhitespaceOutsideQuotes(deconcatenated))
}

func collapseWhitespaceOutsideQuotes(command string) string {
	var b strings.Builder
	var quote rune
	escaped := false
	pendingSpace := false
	for _, r := range command {
		if quote != 0 {
			b.WriteRune(r)
			if escaped {
				escaped = false
				continue
			}
			if quote == '"' && r == '\\' {
				escaped = true
				continue
			}
			if r == quote {
				quote = 0
			}
			continue
		}
		if r == '\'' || r == '"' {
			if pendingSpace && b.Len() > 0 {
				b.WriteByte(' ')
			}
			pendingSpace = false
			quote = r
			b.WriteRune(r)
			continue
		}
		if unicode.IsSpace(r) {
			pendingSpace = b.Len() > 0
			continue
		}
		if pendingSpace {
			b.WriteByte(' ')
			pendingSpace = false
		}
		b.WriteRune(r)
	}
	return b.String()
}
