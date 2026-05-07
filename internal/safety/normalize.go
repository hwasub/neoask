package safety

import (
	"regexp"
	"strings"
)

var (
	commentLineRE   = regexp.MustCompile(`^\s*#`)
	lineContinueRE  = regexp.MustCompile(`\\\n`)
	whitespaceRunRE = regexp.MustCompile(`\s+`)
)

// NormalizeCommandForFallback strips comment-only lines, collapses
// `\<newline>` continuations and whitespace runs, and trims the result.
//
// 1:1 port of `src/safety/normalize.ts`.
func NormalizeCommandForFallback(command string) string {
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
	collapsed := whitespaceRunRE.ReplaceAllString(deconcatenated, " ")
	return strings.TrimSpace(collapsed)
}
