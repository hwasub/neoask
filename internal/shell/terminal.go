package shell

import (
	"path"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

var (
	fullScreenPrograms = wordSet(`vi vim nvim view vimdiff nano pico micro emacs hx helix kak joe mcedit less more most man info
		top htop btop btm atop iotop glances nvtop nethogs iftop powertop tmux screen zellij byobu mc ranger nnn lf yazi vifm ncdu gdu
		tig lazygit lazydocker gitui k9s fzf sk peco dialog whiptail nmtui cfdisk cgdisk alsamixer cmus ncmpcpp mutt neomutt
		weechat irssi lynx w3m links elinks watch visudo vipw vigr sudoedit aptitude telnet ftp sftp mosh gdb lldb ipython`)
	// These are interactive only when they get no script, code or query.
	replPrograms = wordSet(`python python2 python3 node irb lua julia ghci R iex erl bc sh bash zsh fish dash ksh redis-cli
		mongosh sqlite3`)
	databaseClients  = wordSet("psql mysql mariadb")
	containerClients = wordSet("docker podman nerdctl kubectl oc")
	packageManagers  = wordSet("npm pnpm yarn bun")
	wrapperPrograms  = wordSet("sudo doas env command exec time nice timeout setsid stdbuf caffeinate")
)

// NeedsTerminal reports whether command starts a full-screen or interactive
// program, or a background job. Those need the real terminal instead of a pipe.
func NeedsTerminal(command string) bool {
	file, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil {
		return false
	}
	needed := false
	syntax.Walk(file, func(node syntax.Node) bool {
		switch node := node.(type) {
		case *syntax.Stmt:
			needed = needed || node.Background
		case *syntax.CallExpr:
			words := make([]string, len(node.Args))
			for i, word := range node.Args {
				words[i], _ = staticWord(word)
			}
			needed = needed || callNeedsTerminal(words)
		}
		return !needed
	})
	return needed
}

func callNeedsTerminal(words []string) bool {
	for len(words) > 0 {
		if _, wrapper := wrapperPrograms[path.Base(words[0])]; !wrapper {
			break
		}
		next := slices.IndexFunc(words[1:], func(word string) bool { return isInteractiveCandidate(path.Base(word)) })
		if next < 0 {
			return false
		}
		words = words[next+1:]
	}
	if len(words) == 0 {
		return false
	}
	program, args := path.Base(words[0]), words[1:]
	has := func(options ...string) bool {
		return slices.ContainsFunc(args, func(arg string) bool {
			name, _, _ := strings.Cut(arg, "=")
			return slices.Contains(options, name)
		})
	}
	cluster := func(flag string) bool {
		return slices.ContainsFunc(args, func(arg string) bool {
			return len(arg) > 1 && arg[0] == '-' && arg[1] != '-' && strings.Contains(arg, flag)
		})
	}
	operands := slices.DeleteFunc(slices.Clone(args), func(arg string) bool { return strings.HasPrefix(arg, "-") })
	first := ""
	if len(operands) > 0 {
		first = operands[0]
	}
	switch {
	case contains(fullScreenPrograms, program):
		return true
	case contains(replPrograms, program):
		limit := 0
		if program == "sqlite3" {
			limit = 1
		}
		return len(operands) <= limit && !cluster("c") && !cluster("e") && !has("--version", "--help", "-V", "-v", "-h", "--eval", "-p", "--print")
	case contains(databaseClients, program):
		return !cluster("c") && !cluster("e") && !cluster("f") && !cluster("l") &&
			!has("--command", "--execute", "--file", "--list", "--version", "--help")
	case contains(containerClients, program):
		session := slices.ContainsFunc(operands, func(arg string) bool {
			return arg == "exec" || arg == "run" || arg == "attach" || arg == "debug"
		})
		return session && (cluster("t") || has("--tty") || first == "compose" || first == "attach") ||
			(program == "kubectl" || program == "oc") && slices.Contains(operands, "edit")
	case contains(packageManagers, program):
		return (first == "init" || first == "create" || first == "login") && !has("-y", "--yes")
	}
	switch program {
	case "ssh":
		return !sshHasCommand(args)
	case "git":
		return gitNeedsTerminal(first, has, cluster)
	case "crontab":
		return has("-e")
	case "systemctl":
		return first == "edit"
	case "gh":
		return first == "auth" && slices.Contains(operands, "login")
	case "make":
		return has("menuconfig", "nconfig")
	default:
		return false
	}
}

func gitNeedsTerminal(command string, has func(...string) bool, cluster func(string) bool) bool {
	if has("-p", "--patch", "-i", "--interactive") {
		return slices.Contains([]string{"add", "checkout", "commit", "rebase", "reset", "restore", "stash"}, command)
	}
	switch command {
	case "commit":
		return !cluster("m") && !cluster("F") && !cluster("C") && !has("--message", "--file", "--no-edit", "--fixup", "--reuse-message", "--dry-run")
	case "revert":
		return !has("--no-edit", "-n", "--no-commit", "--abort", "--quit")
	case "config":
		return has("-e", "--edit")
	case "mergetool", "difftool":
		return true
	default:
		return false
	}
}

func sshHasCommand(args []string) bool {
	const valueOptions = "BbcDEeFIiJLlmOopQRSWw"
	operands := 0
	for i := 0; i < len(args); i++ {
		if arg := args[i]; operands == 0 && len(arg) > 1 && arg[0] == '-' {
			if arg == "-N" || arg == "-V" || arg == "-G" {
				return true
			}
			if len(arg) == 2 && strings.Contains(valueOptions, arg[1:]) {
				i++
			}
			continue
		}
		operands++
	}
	return operands != 1
}

func isInteractiveCandidate(program string) bool {
	for _, set := range []map[string]struct{}{fullScreenPrograms, replPrograms, databaseClients, containerClients, packageManagers} {
		if contains(set, program) {
			return true
		}
	}
	return slices.Contains([]string{"ssh", "git", "crontab", "systemctl", "gh", "make"}, program)
}

func contains(set map[string]struct{}, word string) bool {
	_, ok := set[word]
	return ok
}
