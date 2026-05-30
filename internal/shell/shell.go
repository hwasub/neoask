package shell

import (
	"regexp"
	"strings"
	"unicode"
)

var shellOperatorPattern = regexp.MustCompile(`(?:\|\||&&|[|<>;\\]|\$\(|\$[A-Za-z_][A-Za-z0-9_]*|\$\{)`)

var placeholderTokenPattern = regexp.MustCompile(`<([A-Z][A-Z0-9_]*)>`)

type ExecutionMode string

const (
	ExecutionArgv  ExecutionMode = "argv"
	ExecutionShell ExecutionMode = "shell"
)

func DetectExecutionMode(command string) ExecutionMode {
	if shellOperatorPattern.MatchString(command) {
		return ExecutionShell
	}
	return ExecutionArgv
}

type Argv struct {
	Program string
	Args    []string
}

func PlanExecution(command string) (ExecutionMode, Argv, bool) {
	mode := DetectExecutionMode(command)
	if mode == ExecutionShell {
		return mode, Argv{}, false
	}
	argv, ok := ParseSimpleArgv(command)
	return mode, argv, ok
}

func ParseSimpleArgv(command string) (Argv, bool) {
	tokens := tokenizeSimpleCommand(command)
	if len(tokens) == 0 || tokens[0] == "" {
		return Argv{}, false
	}
	return Argv{Program: tokens[0], Args: tokens[1:]}, true
}

func PlaceholderNamesInCommand(command string) []string {
	matches := placeholderTokenPattern.FindAllStringSubmatch(command, -1)
	seen := make(map[string]struct{}, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		name := m[1]
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}

func SubstitutePlaceholders(command string, values map[string]string) string {
	return placeholderTokenPattern.ReplaceAllStringFunc(command, func(token string) string {
		match := placeholderTokenPattern.FindStringSubmatch(token)
		if len(match) < 2 {
			return token
		}
		name := match[1]
		value, ok := values[name]
		if !ok {
			return token
		}
		return QuoteValue(value)
	})
}

var safeUnquotedPattern = regexp.MustCompile(`^[A-Za-z0-9_./:@%+=,-]+$`)

func QuoteValue(value string) string {
	if safeUnquotedPattern.MatchString(value) {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func tokenizeSimpleCommand(command string) []string {
	var tokens []string
	var current strings.Builder
	var quote rune
	for _, char := range command {
		if quote != 0 {
			if char == quote {
				quote = 0
				continue
			}
			current.WriteRune(char)
			continue
		}
		if char == '\'' || char == '"' {
			quote = char
			continue
		}
		if unicode.IsSpace(char) {
			if current.Len() > 0 {
				tokens = append(tokens, current.String())
				current.Reset()
			}
			continue
		}
		current.WriteRune(char)
	}
	if current.Len() > 0 {
		tokens = append(tokens, current.String())
	}
	return tokens
}
