package safety

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

const (
	containerValueOptions = `-c --context -H --host --config -l --log-level --tlscacert --tlscert --tlskey -n --namespace
		--connection --url --root --runroot --storage-driver`
	kubectlValueOptions = `-n --namespace --context --cluster --user --kubeconfig -s --server --token --as --as-group
		--as-uid --cache-dir --certificate-authority --client-certificate --client-key --request-timeout
		--tls-server-name -v --v --profile --profile-output --username --password`
)

var (
	blockDevicePattern = regexp.MustCompile(`^/dev/(?:sd[a-z]|hd[a-z]|vd[a-z]|xvd[a-z]|nvme\d|mmcblk\d|r?disk\d|disk/|dm-\d|mapper/|loop\d|md\d|md/|nbd\d|sr\d)` +
		`|(?i)^\\\\\.\\physicaldrive`)
	harmlessDevicePattern = regexp.MustCompile(`^/dev/(?:null|zero|full|stdout|stderr|tty|fd/.*|pts/.*|shm/.*)$`)
	windowsRootPattern    = regexp.MustCompile(`(?i)^(?:[a-z]:|\$\{?env:systemdrive\}?|%systemdrive%)[\\/]*(?:\*(?:\.\*)?)?$`)
	windowsHomePattern    = regexp.MustCompile(`(?i)^(?:\$\{?env:userprofile\}?|%userprofile%|\$\{?env:homepath\}?|%homepath%)[\\/]*(?:\*(?:\.\*)?)?$`)
	homeDirectoryPattern  = regexp.MustCompile(`^(?:~[A-Za-z0-9._-]*|\$HOME)(?:/+(?:\.?\*|\.)?)?$`)
	homeWidePattern       = regexp.MustCompile(`^(?:\.\./.*|(?:[./*?!{},]|\[[^\]]*\]|\$\w+|\$\{[^}]*\}|\$\(.*\)|` + "`.*`" + `)+)$`)
)

func first(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

func isBlockDevice(target string) bool {
	return blockDevicePattern.MatchString(target)
}

func hasDeviceOutput(args []string) bool {
	for _, arg := range args {
		target, ok := strings.CutPrefix(arg, "of=")
		if ok && (isBlockDevice(target) || strings.HasPrefix(target, "/dev/") && !harmlessDevicePattern.MatchString(target)) {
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

// hasLongPrefix also accepts the unambiguous abbreviations GNU tools allow.
func hasLongPrefix(args []string, name string) bool {
	return slices.ContainsFunc(args, func(arg string) bool {
		option, ok := strings.CutPrefix(arg, "--")
		return ok && option != "" && strings.HasPrefix(name, option)
	})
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
	if windowsRootPattern.MatchString(target) {
		return true
	}
	if !strings.HasPrefix(target, "/") {
		return false
	}
	clean := path.Clean(target)
	return clean == "/" || strings.HasPrefix(clean, "/*") || clean == "/.*"
}

// isHomeDirectory matches a home directory itself, or everything in it.
func isHomeDirectory(target string) bool {
	return homeDirectoryPattern.MatchString(target) || windowsHomePattern.MatchString(target)
}

// mayCoverHome matches paths under home that name no folder of their own, such
// as ~/*/* or ~/$DIR with DIR empty, and paths that climb back out of it.
func mayCoverHome(target string) bool {
	rest, ok := strings.CutPrefix(target, "~/")
	if !ok {
		rest, ok = strings.CutPrefix(target, "$HOME/")
	}
	return ok && homeWidePattern.MatchString(path.Clean(strings.TrimLeft(rest, "/")))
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

func gitPushRewrites(args []string) bool {
	if hasShortFlag(args, "f") || hasShortFlag(args, "d") || hasLongFlag(args, "delete") ||
		hasLongFlag(args, "mirror") || hasLongFlag(args, "prune") {
		return true
	}
	for _, arg := range args {
		if strings.HasPrefix(arg, "--force") || strings.HasPrefix(arg, "+") || strings.HasPrefix(arg, ":") && len(arg) > 1 {
			return true
		}
	}
	return false
}

func sendsKillSignal(args []string) bool {
	for i, arg := range args {
		if name, ok := strings.CutPrefix(arg, "--signal="); ok {
			arg = "-" + name
		}
		if (arg == "-s" || arg == "-n" || arg == "--signal") && i+1 < len(args) {
			arg = "-" + args[i+1]
		}
		switch strings.TrimPrefix(strings.ToUpper(arg), "-S") {
		case "-9", "-KILL", "IGKILL", "KILL", "9":
			if strings.HasPrefix(arg, "-") {
				return true
			}
		}
	}
	return false
}

func changesPowerState(prog string, args []string) bool {
	switch prog {
	case "systemctl":
		switch first(afterOptions(args, "-H --host -M --machine -t --type -p --property")) {
		case "poweroff", "reboot", "halt", "kexec", "soft-reboot", "suspend", "hibernate", "hybrid-sleep", "rescue", "emergency":
			return true
		}
		return false
	case "init", "telinit":
		return slices.Contains([]string{"0", "1", "6"}, first(args))
	case "shutdown":
		return len(args) > 0 && !slices.Contains(args, "-c") && !slices.Contains(args, "/a") && !slices.Contains(args, "--help")
	default:
		return !slices.Contains(args, "--help") && !slices.Contains(args, "--version")
	}
}
