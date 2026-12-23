package safety

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// resolvedCommand is what a segment really runs once wrappers such as sudo,
// env, timeout or xargs are removed.
type resolvedCommand struct {
	argv []string
	// offset is the position of argv[0] in the original words.
	offset     int
	script     string
	hasScript  bool
	privileged bool
}

type commandWrapper struct {
	valueOptions string
	operands     int
	assignments  bool
	privileged   bool
}

var commandWrappers = map[string]commandWrapper{
	"sudo": {valueOptions: `-u -g -h -p -C -T -r -t -c -R -D --user --group --host --prompt --chdir --chroot --role
		--type --login-class --command-timeout`, assignments: true, privileged: true},
	"doas":       {valueOptions: "-u -C", privileged: true},
	"pkexec":     {valueOptions: "--user", privileged: true},
	"run0":       {valueOptions: "-u -g -D --user --group --chdir --unit --property --setenv", privileged: true},
	"env":        {valueOptions: "-u --unset -C --chdir", assignments: true},
	"command":    {},
	"builtin":    {},
	"exec":       {valueOptions: "-a"},
	"nohup":      {},
	"timeout":    {valueOptions: "-s --signal -k --kill-after", operands: 1},
	"gtimeout":   {valueOptions: "-s --signal -k --kill-after", operands: 1},
	"nice":       {valueOptions: "-n --adjustment"},
	"ionice":     {valueOptions: "-c --class -n --classdata"},
	"chrt":       {operands: 1},
	"taskset":    {operands: 1},
	"stdbuf":     {valueOptions: "-i -o -e --input --output --error"},
	"setsid":     {},
	"time":       {valueOptions: "-f --format -o --output"},
	"caffeinate": {valueOptions: "-t -w"},
	"busybox":    {},
	"toybox":     {},
	"chroot":     {operands: 1},
	"flock":      {valueOptions: "-w --timeout -E --conflict-exit-code", operands: 1},
	"xargs": {valueOptions: `-I -L -n -P -s -E -d -a --arg-file --delimiter --max-args --max-procs --max-chars
		--max-lines --process-slot-var`},
}

const (
	sshValueOptions   = "-B -b -c -D -E -e -F -I -i -J -L -l -m -O -o -p -Q -R -S -W -w"
	watchValueOptions = "-n --interval -q --equexit"
)

func resolveCommand(argv []string) resolvedCommand {
	out := resolvedCommand{argv: argv}
	advance := func(count int) {
		count = min(count, len(out.argv))
		out.argv, out.offset = out.argv[count:], out.offset+count
	}
	runScript := func(words []string) resolvedCommand {
		out.script, out.hasScript = strings.Join(words, " "), true
		return out
	}
	for len(out.argv) > 0 {
		name, args := commandName(out.argv), out.argv[1:]
		switch name {
		case "eval":
			return runScript(args)
		case "watch":
			return runScript(args[skipOptions(args, watchValueOptions):])
		case "ssh":
			host := skipOptions(args, sshValueOptions)
			if host+1 >= len(args) {
				return out
			}
			return runScript(args[host+1:])
		case "su":
			out.privileged = true
			for i, arg := range args {
				if value, ok := strings.CutPrefix(arg, "--command="); ok {
					return runScript([]string{value})
				}
				if (arg == "-c" || arg == "--command" || arg == "-lc") && i+1 < len(args) {
					return runScript(args[i+1 : i+2])
				}
			}
			return out
		case "command":
			if len(args) > 0 && (args[0] == "-v" || args[0] == "-V") {
				out.argv = nil
				return out
			}
		case "env":
			for i, arg := range args {
				if script, ok := envSplitString(args, i); ok {
					return runScript(script)
				}
				if !strings.HasPrefix(arg, "-") && !isAssignmentWord(arg) {
					break
				}
			}
		}
		wrapper, ok := commandWrappers[name]
		if !ok {
			return out
		}
		out.privileged = out.privileged || wrapper.privileged
		advance(1)
		advance(skipOptions(out.argv, wrapper.valueOptions))
		for wrapper.assignments && len(out.argv) > 0 && isAssignmentWord(out.argv[0]) {
			advance(1)
		}
		advance(wrapper.operands)
	}
	return out
}

func envSplitString(args []string, i int) ([]string, bool) {
	if (args[i] == "-S" || args[i] == "--split-string") && i+1 < len(args) {
		return args[i+1:], true
	}
	for _, prefix := range []string{"--split-string=", "-S"} {
		if value, ok := strings.CutPrefix(args[i], prefix); ok && value != "" {
			return append([]string{value}, args[i+1:]...), true
		}
	}
	return nil, false
}

// skipOptions returns the index of the first operand.
func skipOptions(args []string, valueOptions string) int {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return i + 1
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			return i
		}
		if slices.Contains(strings.Fields(valueOptions), arg) {
			i++
		}
	}
	return len(args)
}

func afterOptions(args []string, valueOptions string) []string {
	return args[min(skipOptions(args, valueOptions), len(args)):]
}

func isAssignmentWord(s string) bool {
	idx := strings.IndexByte(s, '=')
	if idx <= 0 {
		return false
	}
	for i, r := range s[:idx] {
		if r != '_' && !unicode.IsLetter(r) && (i == 0 || !unicode.IsDigit(r)) {
			return false
		}
	}
	return true
}

func isShellCommand(program string) bool {
	switch program {
	case "sh", "bash", "zsh", "fish", "dash", "ksh", "mksh", "ash", "csh", "tcsh", "rbash":
		return true
	default:
		return false
	}
}

// shellOperand returns the index of a shell's first operand and whether -c makes
// that operand the script text instead of a file name.
func shellOperand(argv []string) (index int, inline bool) {
	for i := 1; i < len(argv); i++ {
		arg := argv[i]
		switch {
		case arg == "--":
			return i + 1, inline
		case arg == "--command":
			inline = true
		case arg == "--rcfile" || arg == "--init-file" || arg == "--init-command":
			i++
		case strings.HasPrefix(arg, "--"):
		case len(arg) > 1 && (arg[0] == '-' || arg[0] == '+'):
			inline = inline || arg[0] == '-' && strings.Contains(arg, "c")
			if strings.HasSuffix(strings.ToLower(arg), "o") {
				i++
			}
		default:
			return i, inline
		}
	}
	return len(argv), inline
}

type interpreter struct {
	names *regexp.Regexp
	// inline lists the short options that take code; values lists the ones whose
	// attached text is not a flag cluster.
	inline, values string
	long           []string
}

var interpreters = []interpreter{
	{names: regexp.MustCompile(`^(?:python|pypy)[0-9.]*w?$`), inline: "c", values: "mWX"},
	{names: regexp.MustCompile(`^(?:node|nodejs|bun)$`), inline: "ep", values: "r", long: []string{"--eval", "--print"}},
	{names: regexp.MustCompile(`^perl[0-9.]*$`), inline: "eE", values: "MmIi"},
	{names: regexp.MustCompile(`^ruby[0-9.]*$`), inline: "e", values: "rICi"},
	{names: regexp.MustCompile(`^php[0-9.]*$`), inline: "r", values: "d"},
	{names: regexp.MustCompile(`^(?:lua[0-9.]*|osascript)$`), inline: "e", values: "l"},
}

func findInterpreter(program string) (interpreter, bool) {
	for _, candidate := range interpreters {
		if candidate.names.MatchString(program) {
			return candidate, true
		}
	}
	return interpreter{}, false
}

// inlineCode returns the index of code passed on the interpreter command line.
func (p interpreter) inlineCode(argv []string) (int, bool) {
	for i := 1; i < len(argv); i++ {
		arg := argv[i]
		if arg == "--" || !strings.HasPrefix(arg, "-") || arg == "-" {
			return 0, false
		}
		name, _, attached := strings.Cut(arg, "=")
		if slices.Contains(p.long, name) {
			if attached {
				return i, true
			}
			return min(i+1, len(argv)-1), true
		}
		if strings.HasPrefix(arg, "--") {
			continue
		}
		for _, flag := range arg[1:] {
			if strings.ContainsRune(p.inline, flag) {
				return min(i+1, len(argv)-1), true
			}
			if strings.ContainsRune(p.values, flag) {
				if flag == 'm' && arg == "-m" {
					return 0, false
				}
				break
			}
		}
	}
	return 0, false
}

func (p interpreter) readsStdin(argv []string) bool {
	if _, inline := p.inlineCode(argv); inline {
		return false
	}
	for _, arg := range argv[1:] {
		if arg == "-" {
			return true
		}
		if !strings.HasPrefix(arg, "-") || arg == "-m" {
			return false
		}
	}
	return true
}
