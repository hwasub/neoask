package safety

import (
	"regexp"
	"sort"
	"strings"
)

const maxNestedShellDepth = 3

var forkBombSignatureRE = regexp.MustCompile(`(?:^|[;&|]\s*):\(\)\s*\{\s*:\s*\|\s*:\s*&\s*\}\s*;\s*:`)

func evaluateAnalysis(analysis commandAnalysis, depth int) []SafetyFinding {
	var findings findingSet
	if analysis.Status == parseOpaque {
		findings.add("opaque_shell")
	}
	if forkBombSignatureRE.MatchString(analysis.Normalized) {
		findings.add("fork_bomb")
	}

	for i := range analysis.Segments {
		seg := analysis.Segments[i]
		if seg.Opaque {
			findings.add("opaque_shell")
		}
		findings.addAll(evaluateSegment(seg, depth))
	}
	findings.addAll(evaluatePipelines(analysis.Segments))
	return findings.list()
}

func evaluateSegment(seg commandSegment, depth int) []SafetyFinding {
	var findings findingSet
	if len(seg.Argv) == 0 {
		return nil
	}
	if isSudo(seg.Argv[0]) {
		findings.add("sudo_anything")
	}

	argv := unwrapCommand(seg.Argv)
	prog := commandName(argv)
	if prog == "" {
		return findings.list()
	}

	if script, ok := shellScriptArg(argv); ok {
		if depth >= maxNestedShellDepth || strings.TrimSpace(script) == "" {
			findings.add("opaque_shell")
			return findings.list()
		}
		findings.addAll(evaluateAnalysis(analyzeCommand(script), depth+1))
		return findings.list()
	}

	switch prog {
	case "rm":
		findings.addAll(evaluateRm(argv[1:]))
	case "mkfs":
		findings.add("mkfs_any")
	default:
		if strings.HasPrefix(prog, "mkfs.") {
			findings.add("mkfs_any")
		}
	}

	switch prog {
	case "dd":
		if hasDeviceOutput(argv[1:]) {
			findings.add("dd_to_device")
		}
	case "chmod":
		findings.addAll(evaluateChmod(argv[1:]))
	case "chown":
		findings.addAll(evaluateChown(argv[1:]))
	case "powershell", "pwsh":
		if hasPowerShellEncodedCommand(argv[1:]) {
			findings.add("powershell_encoded_command")
		}
	case "git":
		findings.addAll(evaluateGit(argv[1:]))
	case "find":
		findings.addAll(evaluateFind(argv[1:]))
	case "rg":
		findings.addAll(evaluateRg(argv[1:]))
	case "base64":
		if hasBase64Output(argv[1:]) {
			findings.add("base64_output")
		}
	case "docker":
		if len(argv) >= 3 && argv[1] == "system" && argv[2] == "prune" {
			findings.add("docker_system_prune")
		}
	case "kubectl":
		if len(argv) >= 2 && argv[1] == "delete" {
			findings.add("kubectl_delete")
		}
	case "terraform":
		if len(argv) >= 2 && argv[1] == "destroy" {
			findings.add("terraform_destroy")
		}
	case "kill":
		if hasShortFlag(argv[1:], "9") {
			findings.add("kill_9")
		}
	}
	return findings.list()
}

func evaluatePipelines(segments []commandSegment) []SafetyFinding {
	var findings findingSet
	for i := 0; i+1 < len(segments); i++ {
		left := unwrapCommand(segments[i].Argv)
		right := unwrapCommand(segments[i+1].Argv)
		if segments[i+1].Operator != "|" || !isShellCommand(commandName(right)) {
			continue
		}
		switch commandName(left) {
		case "curl":
			findings.add("curl_pipe_to_shell")
		case "wget":
			findings.add("wget_pipe_to_shell")
		case "base64":
			if hasBase64Decode(left[1:]) {
				findings.add("base64_pipe_to_shell")
			}
		}
	}
	return findings.list()
}

func evaluateRm(args []string) []SafetyFinding {
	var findings findingSet
	recursive := hasShortFlag(args, "r") || hasLongFlag(args, "recursive") || hasLongFlag(args, "dir")
	force := hasShortFlag(args, "f") || hasLongFlag(args, "force")
	if !(recursive && force) {
		return nil
	}
	for _, target := range positionals(args) {
		switch {
		case isRootTarget(target):
			findings.add("rm_rf_root")
		case isHomeTarget(target):
			findings.add("rm_rf_home")
		default:
			findings.add("rm_rf_path")
		}
	}
	return findings.list()
}

func evaluateChmod(args []string) []SafetyFinding {
	var findings findingSet
	recursive := hasShortFlag(args, "R") || hasLongFlag(args, "recursive")
	if !recursive {
		return nil
	}
	mode := ""
	for _, arg := range positionals(args) {
		if mode == "" {
			mode = arg
			continue
		}
		if isRootTarget(arg) && isWorldWritableMode(mode) {
			findings.add("chmod_777_root")
			continue
		}
		findings.add("chmod_recursive")
	}
	if len(findings.ids) == 0 {
		findings.add("chmod_recursive")
	}
	return findings.list()
}

func evaluateChown(args []string) []SafetyFinding {
	var findings findingSet
	recursive := hasShortFlag(args, "R") || hasLongFlag(args, "recursive")
	if !recursive {
		return nil
	}
	pos := positionals(args)
	for i := 1; i < len(pos); i++ {
		if isRootTarget(pos[i]) {
			findings.add("chown_recursive_root")
		} else {
			findings.add("chown_recursive")
		}
	}
	if len(findings.ids) == 0 {
		findings.add("chown_recursive")
	}
	return findings.list()
}

func evaluateGit(args []string) []SafetyFinding {
	var findings findingSet
	if hasUnsafeGitGlobalOption(args) {
		findings.add("git_unsafe_option")
	}
	subIdx := gitSubcommandIndex(args)
	if subIdx < 0 {
		return findings.list()
	}
	sub := args[subIdx]
	subArgs := args[subIdx+1:]
	switch sub {
	case "reset":
		if hasLongFlag(subArgs, "hard") {
			findings.add("git_reset_hard")
		}
	case "clean":
		if hasShortFlag(subArgs, "f") && hasShortFlag(subArgs, "d") {
			findings.add("git_clean_fd")
		}
	case "diff":
		if hasLongFlag(subArgs, "ext-diff") || hasLongFlag(subArgs, "textconv") || hasOutputOption(subArgs) {
			findings.add("git_unsafe_option")
		}
	case "show", "log":
		if hasLongFlag(subArgs, "textconv") || hasOutputOption(subArgs) {
			findings.add("git_unsafe_option")
		}
	case "branch":
		if gitBranchMutates(subArgs) {
			findings.add("git_branch_mutation")
		}
	}
	return findings.list()
}

func evaluateFind(args []string) []SafetyFinding {
	var findings findingSet
	for _, arg := range args {
		switch arg {
		case "-exec", "-execdir", "-ok", "-okdir":
			findings.add("find_exec")
		case "-delete":
			findings.add("find_delete")
		case "-fls", "-fprint", "-fprint0", "-fprintf":
			findings.add("find_write")
		}
	}
	return findings.list()
}

func evaluateRg(args []string) []SafetyFinding {
	var findings findingSet
	for i, arg := range args {
		if arg == "--pre" || strings.HasPrefix(arg, "--pre=") ||
			arg == "--hostname-bin" || strings.HasPrefix(arg, "--hostname-bin=") ||
			arg == "--search-zip" || arg == "-z" || strings.Contains(shortFlagCluster(arg), "z") {
			findings.add("rg_preprocessor")
		}
		if (arg == "--pre" || arg == "--hostname-bin") && i == len(args)-1 {
			findings.add("rg_preprocessor")
		}
	}
	return findings.list()
}

type findingSet struct {
	ids  []string
	seen map[string]struct{}
}

func (s *findingSet) add(ruleID string) {
	if ruleID == "" {
		return
	}
	if s.seen == nil {
		s.seen = make(map[string]struct{})
	}
	if _, ok := nativeRuleIndex[ruleID]; !ok {
		return
	}
	if _, ok := s.seen[ruleID]; ok {
		return
	}
	s.seen[ruleID] = struct{}{}
	s.ids = append(s.ids, ruleID)
}

func (s *findingSet) addAll(findings []SafetyFinding) {
	for _, f := range findings {
		s.add(f.RuleID)
	}
}

func (s *findingSet) list() []SafetyFinding {
	ids := append([]string(nil), s.ids...)
	sort.SliceStable(ids, func(i, j int) bool {
		return severityRank(nativeRuleIndex[ids[i]].Severity) > severityRank(nativeRuleIndex[ids[j]].Severity)
	})
	out := make([]SafetyFinding, 0, len(ids))
	for _, id := range ids {
		out = append(out, finding(id))
	}
	return out
}

func severityRank(severity SafetySeverity) int {
	switch severity {
	case SeverityCritical:
		return 4
	case SeverityHigh:
		return 3
	case SeverityMedium:
		return 2
	case SeverityLow:
		return 1
	default:
		return 0
	}
}
