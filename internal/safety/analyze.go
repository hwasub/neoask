package safety

import (
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

type commandAnalysis struct {
	Normalized string
	Unparsed   bool
	ForkBomb   bool
	Segments   []commandSegment
	Pipelines  [][]pipelineStage
}

// commandSegment is one simple command found anywhere in the input, including
// inside subshells, functions, loops and command substitutions.
type commandSegment struct {
	Argv   []string
	Opaque bool
	// WordSources holds, per Argv word, the download rules hit by commands
	// substituted into that word.
	WordSources  [][]string
	StdinSources []string
	StdinScript  string
	WriteTargets []string
}

type pipelineStage struct{ start, end int }

func analyzeCommand(command string) commandAnalysis {
	analysis := commandAnalysis{Normalized: NormalizeCommandForNative(command)}
	if strings.TrimSpace(command) == "" {
		return analysis
	}
	file, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil {
		analysis.Unparsed = true
		analysis.addTokenSegments(command)
		return analysis
	}
	collector := commandCollector{source: command, analysis: &analysis}
	for _, stmt := range file.Stmts {
		collector.stmt(stmt, false)
	}
	return analysis
}

// addTokenSegments keeps the rules working on fish, zsh or PowerShell text that
// the POSIX parser rejects.
func (a *commandAnalysis) addTokenSegments(command string) {
	for _, pipeline := range splitCommandText(command) {
		stages := make([]pipelineStage, 0, len(pipeline))
		for _, text := range pipeline {
			start := len(a.Segments)
			if argv := splitCommandWords(text); len(argv) > 0 {
				a.Segments = append(a.Segments, commandSegment{Argv: argv, Opaque: true})
			}
			stages = append(stages, pipelineStage{start, len(a.Segments)})
		}
		if len(stages) > 1 {
			a.Pipelines = append(a.Pipelines, stages)
		}
	}
}

type commandCollector struct {
	source   string
	analysis *commandAnalysis
}

func (c *commandCollector) stmt(stmt *syntax.Stmt, opaque bool) {
	if stmt == nil {
		return
	}
	opaque = opaque || stmt.Negated || stmt.Background || stmt.Coprocess || stmt.Disown || len(stmt.Redirs) > 0
	start := len(c.analysis.Segments)
	switch cmd := stmt.Cmd.(type) {
	case nil:
		c.analysis.Segments = append(c.analysis.Segments, commandSegment{Opaque: true})
	case *syntax.CallExpr:
		c.call(cmd, opaque)
	case *syntax.BinaryCmd:
		if isPipe(cmd.Op) {
			c.pipeline(cmd, opaque)
		} else {
			c.stmt(cmd.X, opaque)
			c.stmt(cmd.Y, opaque)
		}
	default:
		if fn, ok := cmd.(*syntax.FuncDecl); ok && fn.Name != nil && pipesIntoItself(fn) {
			c.analysis.ForkBomb = true
		}
		c.analysis.Segments = append(c.analysis.Segments, commandSegment{Opaque: true})
		c.nested(cmd)
	}
	c.redirects(stmt.Redirs, start, len(c.analysis.Segments))
}

func (c *commandCollector) pipeline(cmd *syntax.BinaryCmd, opaque bool) {
	var stages []pipelineStage
	var visit func(stmt *syntax.Stmt)
	visit = func(stmt *syntax.Stmt) {
		if inner, ok := stmt.Cmd.(*syntax.BinaryCmd); ok && isPipe(inner.Op) && len(stmt.Redirs) == 0 {
			visit(inner.X)
			visit(inner.Y)
			return
		}
		start := len(c.analysis.Segments)
		c.stmt(stmt, opaque)
		stages = append(stages, pipelineStage{start, len(c.analysis.Segments)})
	}
	visit(cmd.X)
	visit(cmd.Y)
	c.analysis.Pipelines = append(c.analysis.Pipelines, stages)
}

func (c *commandCollector) call(cmd *syntax.CallExpr, opaque bool) {
	seg := commandSegment{Opaque: opaque || len(cmd.Assigns) > 0 || len(cmd.Args) == 0}
	index := len(c.analysis.Segments)
	c.analysis.Segments = append(c.analysis.Segments, seg)
	for _, assign := range cmd.Assigns {
		c.nested(assign)
	}
	for _, word := range cmd.Args {
		value, static := c.word(word)
		if !static {
			seg.Opaque = true
		}
		seg.Argv = append(seg.Argv, value)
		seg.WordSources = append(seg.WordSources, c.nested(word))
	}
	c.analysis.Segments[index] = seg
}

func (c *commandCollector) redirects(redirs []*syntax.Redirect, start, end int) {
	for _, redir := range redirs {
		var sources []string
		var value string
		var writes, reads bool
		switch redir.Op {
		case syntax.RdrIn, syntax.WordHdoc:
			value, _ = c.word(redir.Word)
			sources, reads = c.nested(redir.Word), true
		case syntax.Hdoc, syntax.DashHdoc:
			if redir.Hdoc != nil {
				value, _ = c.word(redir.Hdoc)
				sources, reads = c.nested(redir.Hdoc), true
			}
		default:
			if redir.Word != nil {
				value, _ = c.word(redir.Word)
				c.nested(redir.Word)
				writes = true
			}
		}
		for i := start; i < end; i++ {
			seg := &c.analysis.Segments[i]
			if writes {
				seg.WriteTargets = append(seg.WriteTargets, value)
			}
			if reads {
				seg.StdinSources = append(seg.StdinSources, sources...)
				if redir.Op != syntax.RdrIn {
					seg.StdinScript = value
				}
			}
		}
	}
}

// nested analyzes every statement inside node and returns the download rules
// those statements hit.
func (c *commandCollector) nested(node syntax.Node) []string {
	start := len(c.analysis.Segments)
	syntax.Walk(node, func(n syntax.Node) bool {
		stmt, ok := n.(*syntax.Stmt)
		if ok {
			c.stmt(stmt, true)
		}
		return !ok
	})
	var sources []string
	for _, seg := range c.analysis.Segments[start:] {
		if id := downloadRule(resolveCommand(seg.Argv).argv); id != "" {
			sources = append(sources, id)
		}
	}
	return sources
}

var windowsWordPattern = regexp.MustCompile(`(?i)^(?:[a-z]:\\|\\\\|\$\{?env:|%[a-z]+%)`)

// word returns the text a program would receive and whether it is fully known.
func (c *commandCollector) word(word *syntax.Word) (string, bool) {
	if word == nil {
		return "", true
	}
	raw := strings.Trim(c.text(word), `"'`)
	if windowsWordPattern.MatchString(raw) {
		return raw, !strings.HasPrefix(raw, "$")
	}
	return c.parts(word.Parts, false)
}

func (c *commandCollector) parts(parts []syntax.WordPart, quoted bool) (string, bool) {
	var out strings.Builder
	static := true
	for _, part := range parts {
		switch part := part.(type) {
		case *syntax.Lit:
			out.WriteString(unescapeShell(part.Value, quoted))
		case *syntax.SglQuoted:
			out.WriteString(part.Value)
			static = static && (!part.Dollar || !strings.Contains(part.Value, `\`))
		case *syntax.DblQuoted:
			value, ok := c.parts(part.Parts, true)
			out.WriteString(value)
			static = static && ok
		case *syntax.ParamExp:
			static = false
			if isPlainHome(part) {
				out.WriteString("$HOME")
			} else {
				out.WriteString(c.text(part))
			}
		default:
			static = false
			out.WriteString(c.text(part))
		}
	}
	return out.String(), static
}

func (c *commandCollector) text(node syntax.Node) string {
	start, end := int(node.Pos().Offset()), int(node.End().Offset())
	if start < 0 || end > len(c.source) || start > end {
		return ""
	}
	return c.source[start:end]
}

func isPlainHome(param *syntax.ParamExp) bool {
	return param.Param != nil && param.Param.Value == "HOME" && !param.Length && !param.Excl &&
		param.Index == nil && param.Slice == nil && param.Repl == nil &&
		(param.Exp == nil || param.Exp.Op != syntax.RemSmallSuffix && param.Exp.Op != syntax.RemLargeSuffix &&
			param.Exp.Op != syntax.RemSmallPrefix && param.Exp.Op != syntax.RemLargePrefix)
}

func isPipe(op syntax.BinCmdOperator) bool {
	return op == syntax.Pipe || op == syntax.PipeAll
}

func pipesIntoItself(fn *syntax.FuncDecl) bool {
	calls := func(stmt *syntax.Stmt) bool {
		call, ok := stmt.Cmd.(*syntax.CallExpr)
		return ok && len(call.Args) == 1 && call.Args[0].Lit() == fn.Name.Value
	}
	found := false
	syntax.Walk(fn.Body, func(node syntax.Node) bool {
		if cmd, ok := node.(*syntax.BinaryCmd); ok && isPipe(cmd.Op) && calls(cmd.X) && calls(cmd.Y) {
			found = true
		}
		return !found
	})
	return found
}

func unescapeShell(value string, quoted bool) string {
	if !strings.Contains(value, `\`) {
		return value
	}
	var out strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] != '\\' || i+1 == len(value) {
			out.WriteByte(value[i])
			continue
		}
		next := value[i+1]
		if quoted && !strings.ContainsRune("$`\"\\\n", rune(next)) {
			out.WriteByte('\\')
			continue
		}
		i++
		if next != '\n' {
			out.WriteByte(next)
		}
	}
	return out.String()
}

func commandName(argv []string) string {
	if len(argv) == 0 {
		return ""
	}
	name := argv[0]
	if idx := strings.LastIndexAny(name, `/\`); idx >= 0 {
		name = name[idx+1:]
	}
	name = strings.ToLower(name)
	return strings.TrimSuffix(name, ".exe")
}
