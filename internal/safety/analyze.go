package safety

import (
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

type parseStatus string

const (
	parseOK     parseStatus = "ok"
	parseOpaque parseStatus = "opaque"
)

type commandAnalysis struct {
	Normalized string
	Status     parseStatus
	Segments   []commandSegment
}

type commandSegment struct {
	Argv     []string
	Operator string
	Opaque   bool
}

func analyzeCommand(command string) commandAnalysis {
	analysis := commandAnalysis{
		Normalized: NormalizeCommandForNative(command),
		Status:     parseOK,
	}
	if strings.TrimSpace(command) == "" {
		return analysis
	}

	file, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil {
		analysis.Status = parseOpaque
		return analysis
	}

	for i, stmt := range file.Stmts {
		op := ""
		if i > 0 {
			op = ";"
		}
		analysis.Segments = append(analysis.Segments, segmentsFromStmt(stmt, op, false)...)
	}
	return analysis
}

func segmentsFromStmt(stmt *syntax.Stmt, op string, inheritedOpaque bool) []commandSegment {
	if stmt == nil || stmt.Cmd == nil {
		return nil
	}
	opaque := inheritedOpaque
	if stmt.Negated || stmt.Background || stmt.Coprocess || stmt.Disown {
		opaque = true
	}
	if len(stmt.Redirs) > 0 {
		opaque = true
	}

	switch cmd := stmt.Cmd.(type) {
	case *syntax.BinaryCmd:
		segments := segmentsFromStmt(cmd.X, op, opaque)
		segments = append(segments, segmentsFromStmt(cmd.Y, cmd.Op.String(), opaque)...)
		return segments
	case *syntax.CallExpr:
		seg := commandSegment{
			Operator: op,
			Opaque:   opaque,
		}
		if len(cmd.Assigns) > 0 {
			seg.Opaque = true
		}
		for _, word := range cmd.Args {
			value, ok := staticWordValue(word)
			if !ok {
				seg.Opaque = true
				value = wordSource(word)
				if value == "" {
					continue
				}
				seg.Argv = append(seg.Argv, value)
				continue
			}
			seg.Argv = append(seg.Argv, value)
		}
		if len(seg.Argv) == 0 {
			seg.Opaque = true
		}
		return []commandSegment{seg}
	default:
		return []commandSegment{{
			Operator: op,
			Opaque:   true,
		}}
	}
}

func staticWordValue(word *syntax.Word) (string, bool) {
	if word == nil {
		return "", false
	}
	var b strings.Builder
	for _, part := range word.Parts {
		value, ok := staticWordPartValue(part)
		if !ok {
			return "", false
		}
		b.WriteString(value)
	}
	return b.String(), true
}

func staticWordPartValue(part syntax.WordPart) (string, bool) {
	switch p := part.(type) {
	case *syntax.Lit:
		return p.Value, true
	case *syntax.SglQuoted:
		return p.Value, true
	case *syntax.DblQuoted:
		var b strings.Builder
		for _, nested := range p.Parts {
			value, ok := staticWordPartValue(nested)
			if !ok {
				return "", false
			}
			b.WriteString(value)
		}
		return b.String(), true
	default:
		return "", false
	}
}

func wordSource(word *syntax.Word) string {
	var b strings.Builder
	if err := syntax.NewPrinter().Print(&b, word); err != nil {
		return ""
	}
	return b.String()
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
