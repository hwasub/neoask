package safety

import (
	"regexp"
	"slices"
	"strings"
)

var (
	windowsDrivePattern    = regexp.MustCompile(`(?i)^[a-z]:\\?$`)
	windowsPathPattern     = regexp.MustCompile(`(?i)^(?:[a-z]:|\\\\|\$\{?env:|%[a-z]+%)`)
	windowsSwitchPattern   = regexp.MustCompile(`(?i)^(?:/[a-z](?::\S+)?)+$`)
	windowsDownloadPattern = regexp.MustCompile(`(?i)\b(?:iwr|irm|curl|wget|invoke-webrequest|invoke-restmethod|downloadstring|downloadfile)\b`)
)

// evaluateWindowsText reads the command with cmd.exe and PowerShell word rules,
// where a backslash is a path separator instead of an escape.
func evaluateWindowsText(command string, depth int) []SafetyFinding {
	var findings findingSet
	for _, pipeline := range splitCommandText(command) {
		downloaded := false
		for _, text := range pipeline {
			argv := resolveCommand(splitCommandWords(text)).argv
			if len(argv) == 0 {
				continue
			}
			prog, args := commandName(argv), argv[1:]
			findings.addAll(evaluateWindowsProgram(prog, args, depth))
			runsInput := prog == "iex" || prog == "invoke-expression" ||
				isPowerShell(prog) && (len(args) == 0 || args[len(args)-1] == "-")
			if runsInput && (downloaded || windowsDownloadPattern.MatchString(strings.Join(args, " "))) {
				findings.add("curl_pipe_to_shell")
			}
			downloaded = downloaded || windowsDownloadPattern.MatchString(text)
		}
	}
	return findings.list()
}

func evaluateWindowsProgram(prog string, args []string, depth int) []SafetyFinding {
	var findings findingSet
	switch prog {
	case "remove-item", "ri", "rm", "del", "erase", "rd", "rmdir":
		return evaluateWindowsDelete(prog, args)
	case "format":
		if slices.ContainsFunc(args, windowsDrivePattern.MatchString) {
			findings.add("mkfs_any")
		}
	case "format-volume":
		findings.add("mkfs_any")
	case "clear-disk", "initialize-disk", "remove-partition":
		findings.add("disk_wipe")
	case "diskpart":
		findings.add("opaque_shell")
	case "restart-computer", "stop-computer":
		findings.add("system_power")
	case "cmd":
		for i, arg := range args {
			if lower := strings.ToLower(arg); lower == "/c" || lower == "/k" || lower == "/r" {
				return evaluateCommand(strings.Join(args[i+1:], " "), depth+1)
			}
		}
	case "iex", "invoke-expression":
		return evaluateCommand(strings.Join(args, " "), depth+1)
	case "powershell", "pwsh":
		for i, arg := range args {
			name, ok := powerShellOption(arg)
			switch {
			case !ok:
				if i == 0 || !strings.HasPrefix(args[i-1], "-") {
					return evaluateCommand(strings.Join(args[i:], " "), depth+1)
				}
			case name == "ec" || strings.HasPrefix("encodedcommand", name):
				findings.add("powershell_encoded_command")
				return findings.list()
			case strings.HasPrefix("command", name):
				if script := strings.Join(args[i+1:], " "); script != "-" {
					return evaluateCommand(script, depth+1)
				}
			case strings.HasPrefix("file", name):
				return nil
			}
		}
	}
	return findings.list()
}

func evaluateWindowsDelete(prog string, args []string) []SafetyFinding {
	cmdStyle := prog != "rm" && prog != "ri" && prog != "remove-item"
	var targets []string
	recursive, force := false, false
	for _, arg := range args {
		if name, ok := powerShellOption(arg); ok {
			switch {
			case name == "whatif":
				return nil
			case strings.HasPrefix("recurse", name):
				recursive = true
			case len(name) > 1 && strings.HasPrefix("force", name):
				force = true
			}
			continue
		}
		if cmdStyle && windowsSwitchPattern.MatchString(arg) {
			switches := strings.ToLower(arg)
			recursive = recursive || strings.Contains(switches, "/s")
			force = force || strings.Contains(switches, "/q") || strings.Contains(switches, "/f")
			continue
		}
		targets = append(targets, arg)
	}
	if !recursive || len(targets) == 0 {
		return nil
	}
	// evaluateRm already covers the POSIX meaning of rm.
	if prog == "rm" && !slices.ContainsFunc(targets, windowsPathPattern.MatchString) {
		return nil
	}
	return evaluateRecursiveDelete(targets, force)
}

func powerShellOption(arg string) (string, bool) {
	if len(arg) < 2 || arg[0] != '-' {
		return "", false
	}
	name, _, _ := strings.Cut(strings.ToLower(strings.TrimLeft(arg, "-")), ":")
	return name, name != ""
}

func isPowerShell(prog string) bool {
	return prog == "powershell" || prog == "pwsh"
}

// splitCommandText splits on command separators outside quotes. The result
// holds one entry per pipeline, each with the text of its stages.
func splitCommandText(command string) [][]string {
	var pipelines [][]string
	var stages []string
	var text strings.Builder
	endStage := func() {
		if stage := strings.TrimSpace(text.String()); stage != "" && !strings.HasPrefix(stage, "#") {
			stages = append(stages, stage)
		}
		text.Reset()
	}
	endPipeline := func() {
		endStage()
		if len(stages) > 0 {
			pipelines = append(pipelines, stages)
		}
		stages = nil
	}
	var quote, previous rune
	runes := []rune(command)
	for i, r := range runes {
		switch {
		case quote != 0:
			text.WriteRune(r)
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
			text.WriteRune(r)
		case r == '|' && previous != '|' && (i+1 == len(runes) || runes[i+1] != '|'):
			endStage()
		case r == ';' || r == '\n' || r == '&' || r == '|' || r == '{' && previous != '$':
			endPipeline()
		default:
			text.WriteRune(r)
		}
		previous = r
	}
	endPipeline()
	return pipelines
}

func splitCommandWords(text string) []string {
	var words []string
	var word strings.Builder
	var quote rune
	inWord := false
	end := func() {
		if inWord {
			words = append(words, word.String())
		}
		word.Reset()
		inWord = false
	}
	for _, r := range text {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				word.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ' || r == '\t' || r == '\r' || r == '(' || r == ')' || r == '}' && !strings.HasPrefix(word.String(), "$"):
			end()
		default:
			word.WriteRune(r)
			inWord = true
		}
	}
	end()
	return words
}
