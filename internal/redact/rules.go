package redact

import (
	"regexp"
	"strings"
	"sync"
)

// secretRule matches a secret in its first participating group, or as a whole
// when the pattern has no group. The text around the group stays readable.
type secretRule struct {
	// Every match contains one of these lower-case literals.
	literals []string
	// scan limits the pattern to the places where a literal occurs. The rule
	// must fit wordScan, and a failed attempt must not read far ahead.
	scan *wordScan
	full func() *regexp.Regexp
	at   func() *regexp.Regexp
}

// wordScan describes patterns that start at a word boundary with any number of
// lead characters followed by a literal.
type wordScan struct {
	lead  func(c byte) bool
	first func(c byte) bool
}

func rule(pattern string, literals ...string) *secretRule {
	return &secretRule{
		literals: literals,
		full:     sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(pattern) }),
		at:       sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^(?:` + pattern + `)`) }),
	}
}

func (r *secretRule) scanning(lead, first func(c byte) bool) *secretRule {
	r.scan = &wordScan{lead: lead, first: first}
	return r
}

func anyCharacter(byte) bool { return true }
func noCharacter(byte) bool  { return false }

func schemeCharacter(c byte) bool {
	return isLetter(c) || c >= '0' && c <= '9' || c == '+' || c == '.' || c == '-'
}

func nameCharacter(c byte) bool { return isWordCharacter(c) || c == '.' || c == '-' }

var secretRules = []*secretRule{
	rule(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----[\s\S]*?(?:-----END [A-Z0-9 ]*PRIVATE KEY-----|\z)`, "-----begin "),
	rule(`\bsk-ant-[A-Za-z0-9_-]{12,}\b`, "sk-ant-"),
	rule(`\bsk-[A-Za-z0-9_-]{12,}\b`, "sk-").scanning(noCharacter, anyCharacter),
	rule(`\b(?:opai|or|oaik)-[A-Za-z0-9_-]{12,}\b`, "opai-", "or-", "oaik-").scanning(noCharacter, anyCharacter),
	rule(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`, "akia", "asia"),
	rule(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|glpat-[A-Za-z0-9_-]{20,}|npm_[A-Za-z0-9]{30,}|hf_[A-Za-z0-9]{30,})`,
		"ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_", "glpat-", "npm_", "hf_"),
	rule(`\b(?:xox[abeoprs]-[A-Za-z0-9-]{10,}|AIza[A-Za-z0-9_-]{35}|[rs]k_(?:live|test)_[A-Za-z0-9]{16,})`,
		"xox", "aiza", "k_live_", "k_test_"),
	rule(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]*`, "eyj"),
	rule(`(?i)\bBearer\s+([A-Za-z0-9._~+/=-]{12,})`, "bearer"),
	rule(`(?i)\bauthorization\\?["']?\s*[:=]\s*\\?["']?basic\s+([A-Za-z0-9+/=]{4,})`, "authorization"),
	rule(`(?i)\b[a-z][a-z0-9+.-]*://[^\s/:@"']*:([^\s/@"']+)@`, "://").scanning(schemeCharacter, isLetter),
	rule(`\bcurl\b[^\n|;]*?\s(?:-u|--user)[\s=]*["']?[^\s:"']+:([^\s"']+)`, "curl"),
	rule(`\b(?:mysql|mysqldump|mysqladmin|mariadb|mariadb-dump)\b[^\n|;]*?\s-p["']?([^\s"']+)`, "mysql", "mariadb"),
	rule(`\b(?:sshpass\s+-p|redis-cli\b[^\n|;]*?\s-a)\s*["']?([^\s"']+)`, "sshpass", "redis-cli"),
	rule(`(?i)\b[a-z0-9_.-]*(?:api[_-]?key|access[_-]?key(?:[_-]?id)?|private[_-]?key|secret[_-]?key|token|secret|password|passwd|passphrase)`+
		`(?:\\?["'])?\s*(?::=|==?|:)\s*(?:\\"((?:[^"\\]|\\[^"])+)\\"|"((?:[^"\\]|\\.)+)"|'([^']+)'|([^"'\\,\s}]+))`,
		"key", "token", "secret", "passw", "passphrase").scanning(nameCharacter, anyCharacter),
}

// scannedText is an input with what the rules need to skip most of it.
type scannedText struct {
	text string
	// lower has the same length as text; only ASCII letters are changed.
	lower string
	// foldsToASCII is set when text contains a letter outside ASCII that a
	// case-insensitive pattern treats as k or s.
	foldsToASCII bool
}

func newScannedText(text string) scannedText {
	return scannedText{
		text: text, lower: lowerASCII(text),
		foldsToASCII: strings.Contains(text, "\u017f") || strings.Contains(text, "\u212a"),
	}
}

// find returns what full().FindAllStringSubmatchIndex(input.text, -1) returns.
func (r *secretRule) find(input scannedText) [][]int {
	if r.scan == nil {
		for _, literal := range r.literals {
			if strings.Contains(input.lower, literal) {
				return r.full().FindAllStringSubmatchIndex(input.text, -1)
			}
		}
		return nil
	}
	if input.foldsToASCII {
		return r.full().FindAllStringSubmatchIndex(input.text, -1)
	}
	var matches [][]int
	next := make([]int, len(r.literals))
	for i := range next {
		next[i] = -1
	}
	for floor, from := 0, 0; ; {
		literal := r.nextLiteral(input.lower, from, next)
		if literal == len(input.text) {
			return matches
		}
		// All starts of one run of lead characters lead to the same literals, so
		// only the first one that satisfies the word boundary needs a try.
		start := literal
		for start > floor && r.scan.lead(input.text[start-1]) {
			start--
		}
		for start < literal && !r.startsAt(input.text, start) {
			start++
		}
		if r.startsAt(input.text, start) {
			if match := r.at().FindStringSubmatchIndex(input.text[start:]); match != nil {
				for i := range match {
					if match[i] >= 0 {
						match[i] += start
					}
				}
				matches = append(matches, match)
				floor, from = match[1], match[1]
				continue
			}
		}
		from = literal + 1
		for from < len(input.text) && r.scan.lead(input.text[from-1]) && r.scan.lead(input.text[from]) {
			from++
		}
	}
}

// nextLiteral returns the first position at or after from where one of the
// literals starts, or the length of text. next caches it for each literal.
func (r *secretRule) nextLiteral(text string, from int, next []int) int {
	first := len(text)
	for i, literal := range r.literals {
		if next[i] < from {
			next[i] = len(text)
			if index := strings.Index(text[from:], literal); index >= 0 {
				next[i] = from + index
			}
		}
		first = min(first, next[i])
	}
	return first
}

func (r *secretRule) startsAt(text string, index int) bool {
	before := index > 0 && isWordCharacter(text[index-1])
	return before != isWordCharacter(text[index]) && r.scan.first(text[index])
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func isWordCharacter(c byte) bool { return isLetter(c) || c >= '0' && c <= '9' || c == '_' }

func lowerASCII(text string) string {
	out := []byte(text)
	for i, c := range out {
		if c >= 'A' && c <= 'Z' {
			out[i] = c + 'a' - 'A'
		}
	}
	return string(out)
}
