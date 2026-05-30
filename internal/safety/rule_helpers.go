package safety

import (
	"strings"
	"unicode"
)

func unwrapCommand(argv []string) []string {
	for len(argv) > 0 {
		switch commandName(argv) {
		case "sudo":
			argv = unwrapSudo(argv[1:])
		case "env":
			argv = unwrapEnv(argv[1:])
		case "command":
			argv = unwrapCommandBuiltin(argv[1:])
		case "builtin", "exec", "nohup":
			argv = argv[1:]
		default:
			return argv
		}
	}
	return argv
}

func unwrapSudo(args []string) []string {
	for len(args) > 0 {
		arg := args[0]
		if arg == "--" {
			return args[1:]
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			return args
		}
		args = args[1:]
		if sudoOptionTakesValue(arg) && len(args) > 0 {
			args = args[1:]
		}
	}
	return args
}

func sudoOptionTakesValue(arg string) bool {
	if strings.HasPrefix(arg, "--user=") || strings.HasPrefix(arg, "--group=") ||
		strings.HasPrefix(arg, "--host=") || strings.HasPrefix(arg, "--prompt=") ||
		strings.HasPrefix(arg, "--chdir=") || strings.HasPrefix(arg, "--role=") ||
		strings.HasPrefix(arg, "--type=") || strings.HasPrefix(arg, "--login-class=") {
		return false
	}
	switch arg {
	case "-u", "-g", "-h", "-p", "-C", "-T", "-r", "-t", "-c", "--user", "--group", "--host", "--prompt", "--chdir", "--role", "--type", "--login-class", "--command-timeout":
		return true
	default:
		return false
	}
}

func unwrapEnv(args []string) []string {
	for len(args) > 0 {
		arg := args[0]
		if arg == "--" {
			return args[1:]
		}
		if strings.HasPrefix(arg, "-") {
			args = args[1:]
			if (arg == "-u" || arg == "--unset") && len(args) > 0 {
				args = args[1:]
			}
			continue
		}
		if isAssignmentWord(arg) {
			args = args[1:]
			continue
		}
		return args
	}
	return args
}

func unwrapCommandBuiltin(args []string) []string {
	for len(args) > 0 {
		arg := args[0]
		if arg == "--" {
			return args[1:]
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			return args
		}
		args = args[1:]
	}
	return args
}

func isAssignmentWord(s string) bool {
	idx := strings.IndexByte(s, '=')
	if idx <= 0 {
		return false
	}
	for i, r := range s[:idx] {
		if i == 0 {
			if r != '_' && !unicode.IsLetter(r) {
				return false
			}
			continue
		}
		if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func isSudo(program string) bool {
	return commandName([]string{program}) == "sudo"
}

func isShellCommand(program string) bool {
	switch program {
	case "sh", "bash", "zsh", "fish", "dash", "ksh":
		return true
	default:
		return false
	}
}

func shellScriptArg(argv []string) (string, bool) {
	if !isShellCommand(commandName(argv)) {
		return "", false
	}
	for i := 1; i < len(argv); i++ {
		arg := argv[i]
		if arg == "--" {
			if i+1 < len(argv) {
				return argv[i+1], true
			}
			return "", false
		}
		if arg == "-c" || arg == "-lc" || arg == "-cl" {
			if i+1 < len(argv) {
				return argv[i+1], true
			}
			return "", true
		}
		if strings.HasPrefix(arg, "-") && strings.Contains(arg, "c") && len(arg) > 1 {
			if i+1 < len(argv) {
				return argv[i+1], true
			}
			return "", true
		}
	}
	return "", false
}

func hasPowerShellEncodedCommand(args []string) bool {
	for _, arg := range args {
		trimmed := strings.TrimLeft(arg, "-/")
		trimmed = strings.ToLower(trimmed)
		switch trimmed {
		case "e", "en", "enc", "enco", "encod", "encode", "encoded", "encodedcommand":
			return true
		}
	}
	return false
}

func hasDeviceOutput(args []string) bool {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if strings.HasPrefix(arg, "of=/dev/") {
			return true
		}
		if arg == "of" && i+1 < len(args) && strings.HasPrefix(args[i+1], "/dev/") {
			return true
		}
	}
	return false
}

func hasShortFlag(args []string, flag string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if strings.HasPrefix(arg, "--") || !strings.HasPrefix(arg, "-") || arg == "-" {
			continue
		}
		if strings.Contains(shortFlagCluster(arg), flag) {
			return true
		}
	}
	return false
}

func hasLongFlag(args []string, name string) bool {
	prefix := "--" + name + "="
	full := "--" + name
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if arg == full || strings.HasPrefix(arg, prefix) {
			return true
		}
	}
	return false
}

func shortFlagCluster(arg string) string {
	if !strings.HasPrefix(arg, "-") || strings.HasPrefix(arg, "--") || arg == "-" {
		return ""
	}
	return strings.TrimLeft(arg, "-")
}

func positionals(args []string) []string {
	out := make([]string, 0, len(args))
	afterDashDash := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if afterDashDash {
			out = append(out, arg)
			continue
		}
		if arg == "--" {
			afterDashDash = true
			continue
		}
		if strings.HasPrefix(arg, "--") {
			if optionTakesValue(arg) && !strings.Contains(arg, "=") && i+1 < len(args) {
				i++
			}
			continue
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			continue
		}
		out = append(out, arg)
	}
	return out
}

func optionTakesValue(arg string) bool {
	switch arg {
	case "--target-directory", "--reference":
		return true
	default:
		return false
	}
}

func isRootTarget(target string) bool {
	target = strings.TrimSpace(target)
	target = strings.TrimRight(target, "/")
	switch target {
	case "", "/":
		return true
	case "/*", "/.", "/..":
		return true
	default:
		return strings.HasPrefix(target, "/*")
	}
}

func isHomeTarget(target string) bool {
	switch target {
	case "~", "~/", "$HOME", "${HOME}", "$HOME/", "${HOME}/":
		return true
	default:
		return strings.HasPrefix(target, "~/") ||
			strings.HasPrefix(target, "$HOME/") ||
			strings.HasPrefix(target, "${HOME}/")
	}
}

func isWorldWritableMode(mode string) bool {
	mode = strings.TrimLeft(mode, "0")
	return mode == "777" || mode == "a+rwx" || mode == "ugo+rwx"
}

func hasBase64Decode(args []string) bool {
	return hasShortFlag(args, "d") || hasShortFlag(args, "D") || hasLongFlag(args, "decode")
}

func hasBase64Output(args []string) bool {
	for i, arg := range args {
		if arg == "-o" || arg == "--output" {
			return i+1 < len(args)
		}
		if strings.HasPrefix(arg, "--output=") {
			return true
		}
		if strings.HasPrefix(arg, "-o") && len(arg) > 2 {
			return true
		}
	}
	return false
}

func hasUnsafeGitGlobalOption(args []string) bool {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return false
		}
		if arg == "-c" || arg == "--config-env" || arg == "--exec-path" ||
			arg == "--git-dir" || arg == "--work-tree" || arg == "-C" {
			return true
		}
		if strings.HasPrefix(arg, "-c") && len(arg) > 2 {
			return true
		}
		if strings.HasPrefix(arg, "--config-env=") || strings.HasPrefix(arg, "--exec-path=") ||
			strings.HasPrefix(arg, "--git-dir=") || strings.HasPrefix(arg, "--work-tree=") {
			return true
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			return false
		}
		if gitGlobalOptionTakesValue(arg) && i+1 < len(args) {
			i++
		}
	}
	return false
}

func gitGlobalOptionTakesValue(arg string) bool {
	switch arg {
	case "-C", "-c", "--git-dir", "--work-tree", "--namespace", "--exec-path", "--config-env":
		return true
	default:
		return false
	}
}

func gitSubcommandIndex(args []string) int {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return -1
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			if gitGlobalOptionTakesValue(arg) && i+1 < len(args) {
				i++
			}
			continue
		}
		return i
	}
	return -1
}

func hasOutputOption(args []string) bool {
	for _, arg := range args {
		if arg == "--output" || strings.HasPrefix(arg, "--output=") {
			return true
		}
	}
	return false
}

func gitBranchMutates(args []string) bool {
	for _, arg := range args {
		if arg == "-d" || arg == "-D" || arg == "-m" || arg == "-M" || arg == "-c" || arg == "-C" ||
			arg == "--delete" || arg == "--move" || arg == "--copy" ||
			strings.Contains(shortFlagCluster(arg), "d") ||
			strings.Contains(shortFlagCluster(arg), "D") ||
			strings.Contains(shortFlagCluster(arg), "m") ||
			strings.Contains(shortFlagCluster(arg), "M") {
			return true
		}
	}
	return len(gitBranchMutationPositionals(args)) > 0
}

func gitBranchMutationPositionals(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			out = append(out, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			out = append(out, arg)
			continue
		}
		if gitBranchQueryOptionTakesValue(arg) && !strings.Contains(arg, "=") && i+1 < len(args) {
			i++
		}
	}
	return out
}

func gitBranchQueryOptionTakesValue(arg string) bool {
	switch arg {
	case "--contains", "--no-contains", "--merged", "--no-merged", "--points-at", "--sort", "--format", "--list":
		return true
	default:
		return false
	}
}
