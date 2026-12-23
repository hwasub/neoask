package safety

import (
	"regexp"
	"slices"
	"strings"
)

var sensitivePathPattern = regexp.MustCompile(`(?i)(?:^|[/\\=])(?:\.env(?:\.[^/\\]+)?|\.ssh|\.aws|\.azure|\.gnupg|\.netrc|\.pgpass|\.npmrc|\.pypirc|\.docker` +
	`|\.git-credentials|\.kube|gcloud|g?shadow|id_(?:rsa|dsa|ecdsa|ed25519)|credentials(?:\.[a-z]+)?|secrets?(?:\.[a-z]+)?` +
	`|environ|[^/\\]+\.(?:pem|p12|pfx|kdbx|keystore|jks))(?:[/\\]|$)`)

type argumentCheck func(args []string) bool

// readOnlyPrograms lists the only programs an automatic inspection may start.
// Each check rejects the options that write, run other programs or use the network.
var readOnlyPrograms = buildReadOnlyPrograms()

// IsReadOnlyInspection reports whether argv is known to only read local state.
func IsReadOnlyInspection(program string, args []string) bool {
	if strings.ContainsAny(program, `/\`) {
		return false
	}
	for _, arg := range args {
		if strings.Contains(arg, "://") || sensitivePathPattern.MatchString(arg) {
			return false
		}
	}
	if len(args) == 1 && args[0] == "--version" {
		return true
	}
	check, ok := readOnlyPrograms[commandName([]string{program})]
	return ok && check(args)
}

func buildReadOnlyPrograms() map[string]argumentCheck {
	out := map[string]argumentCheck{
		"file":        without("-C", "--compile"),
		"tree":        without("-o", "-R"),
		"sort":        without("-o", "--output", "--compress-program", "-T", "--temporary-directory"),
		"uniq":        func(args []string) bool { return len(positionals(args)) <= 1 },
		"rg":          func(args []string) bool { return len(evaluateRg(args)) == 0 },
		"find":        func(args []string) bool { return len(evaluateFind(args)) == 0 },
		"fd":          without("-x", "--exec", "-X", "--exec-batch"),
		"date":        readOnlyDate,
		"hostname":    onlyOptions("-f", "-s", "-i", "-I", "-d", "-A", "--fqdn", "--long", "--short"),
		"sysctl":      readOnlySysctl,
		"ip":          readOnlyIP,
		"ifconfig":    func(args []string) bool { return len(args) == 0 || len(args) == 1 },
		"ss":          without("-K", "--kill", "-D", "--diag"),
		"mount":       onlyOptions("-l"),
		"crontab":     exactly("-l"),
		"ipconfig":    onlyOptions("/all"),
		"dmesg":       without("-c", "-C", "-n", "-D", "-E", "--read-clear", "--clear", "--console-level", "--console-off", "--console-on"),
		"journalctl":  without("--rotate", "--flush", "--sync", "--relinquish-var", "--smart-relinquish-var", "--vacuum-size", "--vacuum-time", "--vacuum-files", "--cursor-file", "--setup-keys", "--update-catalog"),
		"nvidia-smi":  readOnlyNvidia,
		"dpkg":        firstIn("-l", "-L", "-s", "-S", "--list", "--listfiles", "--status", "--search", "--print-architecture"),
		"dpkg-query":  firstIn("-l", "-L", "-s", "-S", "-W", "--list", "--listfiles", "--status", "--search", "--show"),
		"rpm":         func(args []string) bool { return strings.HasPrefix(first(args), "-q") || first(args) == "--query" },
		"pacman":      func(args []string) bool { return strings.HasPrefix(first(args), "-Q") },
		"apt":         firstIn("list"),
		"snap":        firstIn("list"),
		"flatpak":     firstIn("list"),
		"brew":        firstIn("list", "ls", "--prefix", "--cellar", "leaves"),
		"pip":         firstIn("list", "show", "freeze"),
		"pip3":        firstIn("list", "show", "freeze"),
		"npm":         firstIn("ls", "list", "root", "prefix", "-v"),
		"node":        exactly("-v"),
		"java":        exactly("-version"),
		"go":          readOnlyGo,
		"tar":         readOnlyTar,
		"unzip":       func(args []string) bool { return len(args) == 2 && args[0] == "-l" },
		"ffprobe":     func(args []string) bool { return !slices.Contains(args, "-o") && !slices.Contains(args, "-report") },
		"ps":          readOnlyPS,
		"git":         readOnlyGit,
		"docker":      readOnlyContainer,
		"podman":      readOnlyContainer,
		"kubectl":     readOnlyKubectl,
		"systemctl":   firstIn("status", "show", "cat", "is-active", "is-enabled", "is-failed", "is-system-running", "list-units", "list-unit-files", "list-timers", "list-sockets", "list-dependencies", "get-default"),
		"launchctl":   firstIn("list", "print"),
		"timedatectl": readOnlyControl,
		"hostnamectl": readOnlyControl,
		"localectl":   readOnlyControl,
		"loginctl":    firstIn("list-sessions", "list-users"),
		"diskutil":    firstIn("list", "info"),
		"pmset":       firstIn("-g"),
		"defaults":    firstIn("read", "read-type", "domains"),
		"zfs":         firstIn("list", "get"),
		"zpool":       firstIn("list", "status"),
	}
	for _, name := range strings.Fields(`ls cat head tail wc stat pwd whoami id groups uname uptime which where whereis
		realpath readlink dirname basename du df free lsblk lscpu lsmod lspci lsusb lsof pgrep nproc arch sw_vers
		locale cut nl tac strings md5sum sha1sum sha256sum sha512sum shasum cksum cmp diff od hexdump grep egrep fgrep
		jq getconf echo printf true test netstat blkid lvs pvs vgs apt-cache mdls mdfind system_profiler systeminfo
		tasklist ver findmnt`) {
		out[name] = func([]string) bool { return true }
	}
	return out
}

// without rejects the given options, including --name=value, attached values
// and short options inside a cluster.
func without(options ...string) argumentCheck {
	return func(args []string) bool {
		for _, arg := range args {
			name, _, _ := strings.Cut(arg, "=")
			for _, option := range options {
				if name == option || strings.HasPrefix(option, "--") && len(name) > 3 && strings.HasPrefix(option, name) {
					return false
				}
				if len(option) == 2 && strings.Contains(shortFlagCluster(arg), option[1:]) {
					return false
				}
			}
		}
		return true
	}
}

func onlyOptions(options ...string) argumentCheck {
	return func(args []string) bool {
		return !slices.ContainsFunc(args, func(arg string) bool { return !slices.Contains(options, arg) })
	}
}

func exactly(want ...string) argumentCheck {
	return func(args []string) bool { return slices.Equal(args, want) }
}

func firstIn(options ...string) argumentCheck {
	return func(args []string) bool { return slices.Contains(options, first(args)) }
}

func readOnlyDate(args []string) bool {
	return !slices.ContainsFunc(args, func(arg string) bool {
		return !strings.HasPrefix(arg, "+") && arg != "-u" && arg != "--utc" && arg != "-R" && !strings.HasPrefix(arg, "-I")
	})
}

// readOnlyPS rejects the BSD e flag, which prints process environments.
func readOnlyPS(args []string) bool {
	return !slices.ContainsFunc(args, func(arg string) bool {
		return !strings.HasPrefix(arg, "-") && strings.HasPrefix(strings.Trim(arg, "aufxwljvSTrc"), "e")
	})
}

func readOnlySysctl(args []string) bool {
	return !slices.ContainsFunc(args, func(arg string) bool {
		return strings.Contains(arg, "=") || strings.HasPrefix(arg, "-") && arg != "-n" && arg != "-a" && arg != "-e"
	})
}

func readOnlyIP(args []string) bool {
	rest := afterOptions(args, "")
	if slices.ContainsFunc(args[:len(args)-len(rest)], func(arg string) bool {
		return strings.HasPrefix(strings.TrimLeft(arg, "-"), "b") && !strings.HasPrefix(strings.TrimLeft(arg, "-"), "br") ||
			strings.HasPrefix(strings.TrimLeft(arg, "-"), "n")
	}) || !slices.Contains([]string{"a", "addr", "address", "r", "route", "l", "link", "neigh", "rule"}, first(rest)) {
		return false
	}
	return len(rest) == 1 || slices.Contains([]string{"show", "list", "ls", "get"}, rest[1])
}

func readOnlyNvidia(args []string) bool {
	return !slices.ContainsFunc(args, func(arg string) bool {
		return arg != "-L" && arg != "-q" && !strings.HasPrefix(arg, "--query-") && !strings.HasPrefix(arg, "--format=")
	})
}

func readOnlyGo(args []string) bool {
	return first(args) == "version" || first(args) == "env" && !slices.ContainsFunc(args[1:], func(arg string) bool {
		return strings.HasPrefix(arg, "-") && arg != "-json"
	})
}

var tarListPattern = regexp.MustCompile(`^-?[tvzjJf]*t[tvzjJ]*f$`)

func readOnlyTar(args []string) bool {
	return len(args) == 2 && tarListPattern.MatchString(args[0])
}

func readOnlyControl(args []string) bool {
	return len(args) == 0 || len(args) == 1 && (args[0] == "status" || args[0] == "show")
}

func readOnlyGit(args []string) bool {
	if len(args) == 0 || len(evaluateGit(args)) > 0 {
		return false
	}
	rest := args[1:]
	if !without("--output", "-O", "--open-files-in-pager", "--ext-diff", "--textconv", "--upload-pack", "--exec")(rest) {
		return false
	}
	switch args[0] {
	case "status", "log", "show", "diff", "rev-parse", "describe", "ls-files", "ls-tree", "blame", "shortlog",
		"rev-list", "cat-file", "branch", "name-rev", "merge-base", "diff-tree", "for-each-ref", "count-objects", "grep", "version":
		return true
	case "stash":
		return first(rest) == "list" || first(rest) == "show"
	case "worktree":
		return first(rest) == "list"
	case "remote":
		return len(rest) == 0 || slices.Contains([]string{"-v", "--verbose", "get-url"}, rest[0]) && !slices.Contains(rest, "add") && !slices.Contains(rest, "remove")
	case "tag":
		return len(rest) == 0 || rest[0] == "-l" || rest[0] == "--list"
	case "reflog":
		return len(rest) == 0 || rest[0] == "show"
	case "config":
		return slices.Contains([]string{"--list", "-l", "--get", "--get-all", "--get-regexp", "get", "list"}, first(rest))
	default:
		return false
	}
}

func readOnlyContainer(args []string) bool {
	if len(args) == 0 {
		return false
	}
	verb := first(args[1:])
	switch args[0] {
	case "ps", "images", "version", "info", "inspect", "port", "top":
		return true
	case "logs":
		return without("-f", "--follow")(args[1:])
	case "container", "image", "volume", "network", "context":
		return verb == "ls" || verb == "list" || verb == "inspect"
	case "compose":
		return verb == "ps" || verb == "ls" || verb == "images"
	default:
		return false
	}
}

func readOnlyKubectl(args []string) bool {
	if slices.ContainsFunc(args, func(arg string) bool {
		return strings.Contains(strings.ToLower(arg), "secret") || strings.HasPrefix(arg, "--raw")
	}) {
		return false
	}
	switch first(args) {
	case "get", "describe", "api-resources", "version":
		return true
	case "config":
		return slices.Contains([]string{"get-contexts", "current-context", "get-clusters"}, first(args[1:]))
	default:
		return false
	}
}
