package safety

import (
	"regexp"
	"slices"
	"sort"
	"strings"
)

const maxNestedShellDepth = 3

var forkBombSignatureRE = regexp.MustCompile(`(?:^|[;&|]\s*):\(\)\s*\{\s*:\s*\|\s*:\s*&\s*\}\s*;\s*:`)

func evaluateCommand(command string, depth int) []SafetyFinding {
	var findings findingSet
	if depth > maxNestedShellDepth || depth > 0 && strings.TrimSpace(command) == "" {
		findings.add("opaque_shell")
		return findings.list()
	}
	analysis := analyzeCommand(command)
	if analysis.Unparsed {
		findings.add("opaque_shell")
	}
	if analysis.ForkBomb || forkBombSignatureRE.MatchString(analysis.Normalized) {
		findings.add("fork_bomb")
	}
	for _, seg := range analysis.Segments {
		if seg.Opaque {
			findings.add("opaque_shell")
		}
		findings.addAll(evaluateSegment(seg, depth))
	}
	findings.addAll(evaluatePipelines(analysis, depth))
	findings.addAll(evaluateWindowsText(command, depth))
	return findings.list()
}

func evaluateSegment(seg commandSegment, depth int) []SafetyFinding {
	var findings findingSet
	for _, target := range seg.WriteTargets {
		if isBlockDevice(target) {
			findings.add("dd_to_device")
		}
	}
	resolved := resolveCommand(seg.Argv)
	if resolved.privileged {
		findings.add("sudo_anything")
	}
	argv := resolved.argv
	switch prog := commandName(argv); {
	case resolved.hasScript:
		findings.addAll(evaluateCommand(resolved.script, depth+1))
		for i := resolved.offset; i < len(seg.WordSources); i++ {
			findings.addIDs(seg.WordSources[i])
		}
	case len(argv) == 0:
	case isShellCommand(prog):
		index, inline := shellOperand(argv)
		if inline {
			script := ""
			if index < len(argv) {
				script = argv[index]
			}
			findings.addAll(evaluateCommand(script, depth+1))
		}
		findings.addIDs(seg.wordSources(resolved.offset + index))
		if readsScriptFromStdin(seg, depth) {
			findings.addIDs(seg.StdinSources)
			if seg.StdinScript != "" {
				findings.addAll(evaluateCommand(seg.StdinScript, depth+1))
			}
		}
	case prog == "source" || prog == ".":
		findings.addIDs(seg.wordSources(resolved.offset + 1))
	default:
		if language, ok := findInterpreter(prog); ok {
			if index, inline := language.inlineCode(argv); inline {
				findings.add("inline_code")
				findings.addIDs(seg.wordSources(resolved.offset + index))
			}
			if language.readsStdin(argv) {
				findings.addIDs(seg.StdinSources)
			}
		}
		findings.addAll(evaluateProgram(prog, argv[1:]))
		if prog == "find" {
			for _, command := range findCommands(argv[1:]) {
				findings.addAll(evaluateSegment(commandSegment{Argv: command}, depth))
			}
		}
		findings.addAll(evaluateWindowsProgram(prog, argv[1:], depth))
	}
	return findings.list()
}

func (s commandSegment) wordSources(index int) []string {
	if index < 0 || index >= len(s.WordSources) {
		return nil
	}
	return s.WordSources[index]
}

func evaluateProgram(prog string, args []string) []SafetyFinding {
	var findings findingSet
	switch prog {
	case "rm":
		return evaluateRm(args)
	case "chmod":
		return evaluateChmod(args)
	case "chown", "chgrp":
		return evaluateChown(args)
	case "git":
		return evaluateGit(args)
	case "find":
		return evaluateFind(args)
	case "rg":
		return evaluateRg(args)
	case "docker", "podman", "nerdctl":
		return evaluateContainer(args)
	case "dd":
		if hasDeviceOutput(args) {
			findings.add("dd_to_device")
		}
	case "tee", "cp", "mv", "install":
		if targets := positionals(args); len(targets) > 0 && isBlockDevice(targets[len(targets)-1]) {
			findings.add("dd_to_device")
		}
	case "wipefs":
		if (hasShortFlag(args, "a") || hasLongFlag(args, "all") || hasShortFlag(args, "o") || hasLongFlag(args, "offset")) &&
			!hasShortFlag(args, "n") && !hasLongFlag(args, "no-act") {
			findings.add("disk_wipe")
		}
	case "shred":
		if slices.ContainsFunc(positionals(args), isBlockDevice) {
			findings.add("disk_wipe")
		}
	case "blkdiscard":
		if len(positionals(args)) > 0 {
			findings.add("disk_wipe")
		}
	case "sgdisk":
		if hasShortFlag(args, "Z") || hasShortFlag(args, "o") || hasLongFlag(args, "zap-all") || hasLongFlag(args, "clear") {
			findings.add("disk_wipe")
		}
	case "diskutil":
		verb := strings.ToLower(first(args))
		if strings.HasPrefix(verb, "erase") || strings.HasPrefix(verb, "partition") || verb == "zerodisk" || verb == "secureerase" {
			findings.add("mkfs_any")
		}
	case "base64":
		if hasBase64Output(args) {
			findings.add("base64_output")
		}
	case "kubectl", "oc":
		if first(afterOptions(args, kubectlValueOptions)) == "delete" {
			findings.add("kubectl_delete")
		}
	case "terraform", "tofu", "terragrunt":
		command := afterOptions(args, "")
		if first(command) == "destroy" || first(command) == "apply" &&
			(slices.Contains(command, "-destroy") || slices.Contains(command, "--destroy")) {
			findings.add("terraform_destroy")
		}
	case "kill", "pkill", "killall":
		if sendsKillSignal(args) {
			findings.add("kill_9")
		}
	case "crontab":
		if hasShortFlag(args, "r") {
			findings.add("crontab_remove")
		}
	case "shutdown", "reboot", "poweroff", "halt", "init", "telinit", "systemctl":
		if changesPowerState(prog, args) {
			findings.add("system_power")
		}
	case "awk", "gawk", "mawk", "nawk":
		if slices.ContainsFunc(args, func(arg string) bool { return strings.Contains(arg, "system(") }) {
			findings.add("inline_code")
		}
	default:
		if prog == "mkfs" || strings.HasPrefix(prog, "mkfs.") {
			findings.add("mkfs_any")
		}
	}
	return findings.list()
}

func evaluatePipelines(analysis commandAnalysis, depth int) []SafetyFinding {
	var findings findingSet
	for _, stages := range analysis.Pipelines {
		var downloaded []string
		echoed := ""
		for _, stage := range stages {
			segments := analysis.Segments[stage.start:stage.end]
			if stage != stages[0] && slices.ContainsFunc(segments, func(seg commandSegment) bool {
				return readsScriptFromStdin(seg, depth)
			}) {
				findings.add("opaque_shell")
				findings.addIDs(downloaded)
				if echoed != "" {
					findings.addAll(evaluateCommand(echoed, depth+1))
				}
			}
			echoed = ""
			for _, seg := range segments {
				argv := resolveCommand(seg.Argv).argv
				if id := downloadRule(argv); id != "" {
					downloaded = append(downloaded, id)
				}
				if name := commandName(argv); len(segments) == 1 && (name == "echo" || name == "printf") {
					echoed = strings.ReplaceAll(strings.Join(argv[1:], " "), `\n`, "\n")
				}
			}
		}
	}
	return findings.list()
}

// downloadRule names the rule to report when the output of argv is executed.
func downloadRule(argv []string) string {
	switch commandName(argv) {
	case "curl":
		return "curl_pipe_to_shell"
	case "wget":
		return "wget_pipe_to_shell"
	case "base64":
		if hasBase64Decode(argv[1:]) {
			return "base64_pipe_to_shell"
		}
	}
	return ""
}

func readsScriptFromStdin(seg commandSegment, depth int) bool {
	resolved := resolveCommand(seg.Argv)
	argv := resolved.argv
	script := ""
	prog := commandName(argv)
	switch {
	case resolved.hasScript:
		script = resolved.script
	case isShellCommand(prog):
		index, inline := shellOperand(argv)
		if !inline {
			return index >= len(argv) || hasShortFlag(argv[1:], "s") || argv[index] == "-" || argv[index] == "/dev/stdin"
		}
		if index < len(argv) {
			script = argv[index]
		}
	default:
		language, ok := findInterpreter(prog)
		return ok && language.readsStdin(argv)
	}
	if script == "" || depth >= maxNestedShellDepth {
		return false
	}
	return slices.ContainsFunc(analyzeCommand(script).Segments, func(nested commandSegment) bool {
		return readsScriptFromStdin(nested, depth+1)
	})
}

func evaluateRm(args []string) []SafetyFinding {
	if !hasShortFlag(args, "r") && !hasShortFlag(args, "R") && !hasLongPrefix(args, "recursive") {
		return nil
	}
	force := hasShortFlag(args, "f") || hasLongPrefix(args, "force")
	return evaluateRecursiveDelete(positionals(args), force)
}

func evaluateRecursiveDelete(targets []string, force bool) []SafetyFinding {
	var findings findingSet
	pathRule := "rm_recursive"
	if force {
		pathRule = "rm_rf_path"
	}
	for _, target := range targets {
		switch {
		case isRootTarget(target):
			findings.add("rm_rf_root")
		case isHomeDirectory(target) || force && isInsideHome(target):
			findings.add("rm_rf_home")
		default:
			findings.add(pathRule)
		}
	}
	if len(targets) == 0 {
		findings.add(pathRule)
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
	force := hasShortFlag(subArgs, "f") || hasLongFlag(subArgs, "force")
	dryRun := hasShortFlag(subArgs, "n") || hasLongFlag(subArgs, "dry-run")
	switch sub {
	case "reset":
		if hasLongFlag(subArgs, "hard") {
			findings.add("git_reset_hard")
		}
	case "clean":
		if force && !dryRun {
			findings.add("git_clean_fd")
		}
	case "checkout":
		separator := slices.Index(subArgs, "--")
		if force || separator >= 0 && separator+1 < len(subArgs) || slices.Contains(subArgs, ".") {
			findings.add("git_discard_changes")
		}
	case "switch":
		if force || hasLongFlag(subArgs, "discard-changes") {
			findings.add("git_discard_changes")
		}
	case "restore":
		staged := hasShortFlag(subArgs, "S") || hasLongFlag(subArgs, "staged")
		if !staged || hasShortFlag(subArgs, "W") || hasLongFlag(subArgs, "worktree") {
			findings.add("git_discard_changes")
		}
	case "stash":
		if first(subArgs) == "drop" || first(subArgs) == "clear" {
			findings.add("git_discard_changes")
		}
	case "push":
		if !dryRun && gitPushRewrites(subArgs) {
			findings.add("git_force_push")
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

func evaluateContainer(args []string) []SafetyFinding {
	var findings findingSet
	command := afterOptions(args, containerValueOptions)
	if len(command) < 2 {
		return nil
	}
	switch rest := command[1:]; command[0] {
	case "system":
		if rest[0] == "prune" {
			findings.add("docker_system_prune")
		}
	case "volume":
		if rest[0] == "rm" || rest[0] == "remove" || rest[0] == "prune" {
			findings.add("docker_volume_remove")
		}
	case "compose":
		rest = afterOptions(rest, "-f --file -p --project-name --profile --env-file --project-directory --ansi --parallel")
		if first(rest) == "down" && (hasShortFlag(rest, "v") || hasLongFlag(rest, "volumes")) {
			findings.add("docker_volume_remove")
		}
	}
	return findings.list()
}

// findCommands returns the commands that find starts for its matches.
func findCommands(args []string) [][]string {
	var commands [][]string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-exec", "-execdir", "-ok", "-okdir":
			start := i + 1
			for i = start; i < len(args) && args[i] != ";" && args[i] != "+"; i++ {
			}
			commands = append(commands, args[start:i])
		}
	}
	return commands
}

func evaluateFind(args []string) []SafetyFinding {
	var findings findingSet
	if len(findCommands(args)) > 0 {
		findings.add("find_exec")
	}
	for _, arg := range args {
		switch arg {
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

func (s *findingSet) addIDs(ids []string) {
	for _, id := range ids {
		s.add(id)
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
