package shell

import (
	"regexp"
	"strings"
)

// posixBuiltins only work inside a shell. Builtins that also exist as programs,
// such as echo, test and printf, are left out.
var posixBuiltins = wordSet(`. : alias bg bind builtin cd command declare dirs disown eval exec exit
	export fc fg hash history jobs let local logout popd pushd read readonly return set setopt shift shopt
	source times trap type typeset ulimit umask unalias unset unsetopt wait`)

var windowsShellCommands = wordSet(`assoc call cd chdir cls color copy date del dir echo endlocal erase exit
	for ftype goto if md mkdir mklink move path pause popd prompt pushd rd rem ren rename rmdir set setlocal
	shift start time title type ver verify vol
	cat clc clear cp curl diff epcsv fl foreach ft gc gci gcm gi gl gm gp gps group gsv h history iex ii ipcsv
	irm iwr kill lp ls man measure mi mount mv ni ogv ps pwd r ri rm rmo rni rv sajb sal saps sc select sl
	sleep sort sp spps spsv sv tee wget where write`)

var powerShellCmdlet = regexp.MustCompile(`^[A-Za-z]+-[A-Za-z]+$`)

func needsShell(goos, program string) bool {
	if goos != "windows" {
		_, ok := posixBuiltins[program]
		return ok
	}
	_, ok := windowsShellCommands[strings.ToLower(program)]
	return ok || powerShellCmdlet.MatchString(program)
}

func wordSet(words string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, word := range strings.Fields(words) {
		out[word] = struct{}{}
	}
	return out
}
