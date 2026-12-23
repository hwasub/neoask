package shell

import (
	"regexp"
	"runtime"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

var placeholderTokenPattern = regexp.MustCompile(`<([A-Z][A-Z0-9_]*)>`)

type ExecutionMode string

const (
	ExecutionArgv  ExecutionMode = "argv"
	ExecutionShell ExecutionMode = "shell"
)

type Argv struct {
	Program string
	Args    []string
}

// PlanExecution picks argv mode only when running the program directly means
// the same thing as handing the text to a shell.
func PlanExecution(command string) (ExecutionMode, Argv, bool) {
	return planExecutionFor(runtime.GOOS, command)
}

func planExecutionFor(goos, command string) (ExecutionMode, Argv, bool) {
	if strings.TrimSpace(command) == "" {
		return ExecutionArgv, Argv{}, false
	}
	if goos == "windows" && strings.ContainsAny(command, "%`^@") {
		return ExecutionShell, Argv{}, false
	}
	tokens, ok := staticArgv(command)
	if !ok || needsShell(goos, tokens[0]) {
		return ExecutionShell, Argv{}, false
	}
	return ExecutionArgv, Argv{Program: tokens[0], Args: tokens[1:]}, true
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

var homePrefixPattern = regexp.MustCompile(`^~(?:/|$)`)

// QuoteValue quotes a user-entered value as one word. A leading ~/ stays
// outside the quotes so the shell still expands it.
func QuoteValue(value string) string {
	return quoteValueFor(runtime.GOOS, value)
}

func quoteValueFor(goos, value string) string {
	if safeUnquotedPattern.MatchString(value) {
		return value
	}
	if goos == "windows" {
		return "'" + strings.ReplaceAll(value, "'", "''") + "'"
	}
	if home := homePrefixPattern.FindString(value); home != "" {
		rest := value[len(home):]
		if rest == "" {
			return home
		}
		return home + quoteValueFor(goos, rest)
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// staticArgv returns the words of a single simple command whose words need no
// expansion, assignment, redirection or job control.
func staticArgv(command string) ([]string, bool) {
	file, err := syntax.NewParser(syntax.KeepComments(true)).Parse(strings.NewReader(command), "")
	if err != nil || len(file.Stmts) != 1 || len(file.Last) > 0 {
		return nil, false
	}
	stmt := file.Stmts[0]
	if len(stmt.Comments) > 0 || len(stmt.Redirs) > 0 || stmt.Semicolon.IsValid() ||
		stmt.Negated || stmt.Background || stmt.Coprocess || stmt.Disown {
		return nil, false
	}
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Assigns) > 0 || len(call.Args) == 0 {
		return nil, false
	}
	tokens := make([]string, 0, len(call.Args))
	for _, word := range call.Args {
		value, ok := staticWord(word)
		if !ok {
			return nil, false
		}
		tokens = append(tokens, value)
	}
	return tokens, tokens[0] != ""
}

func staticWord(word *syntax.Word) (string, bool) {
	var out strings.Builder
	for _, part := range word.Parts {
		switch part := part.(type) {
		case *syntax.Lit:
			// These trigger expansion or escaping when unquoted.
			if strings.ContainsAny(part.Value, `\*?[]{}~`) {
				return "", false
			}
			out.WriteString(part.Value)
		case *syntax.SglQuoted:
			if part.Dollar {
				return "", false
			}
			out.WriteString(part.Value)
		case *syntax.DblQuoted:
			if part.Dollar {
				return "", false
			}
			for _, nested := range part.Parts {
				literal, ok := nested.(*syntax.Lit)
				if !ok || strings.Contains(literal.Value, `\`) {
					return "", false
				}
				out.WriteString(literal.Value)
			}
		default:
			return "", false
		}
	}
	return out.String(), true
}
