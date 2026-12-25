package plain

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/hwasub/neoask/internal/i18n"
	decisionpolicy "github.com/hwasub/neoask/internal/ui/decision"
)

// SelectOption renders a numbered list on out and reads a selection from the
// scanner, matching the ask flow's plain choice prompt: Enter keeps the
// default, out-of-range or non-numeric input re-prompts. EOF keeps the
// default.
func SelectOption(scanner *bufio.Scanner, out io.Writer, message string, labels []string, defaultIndex int) int {
	if defaultIndex < 0 || defaultIndex >= len(labels) {
		defaultIndex = 0
	}
	for {
		fmt.Fprintln(out, message)
		for i, label := range labels {
			fmt.Fprintf(out, "  %d) %s\n", i+1, label)
		}
		fmt.Fprint(out, i18n.T("ui.plain.prompt.choice_input", len(labels), labels[defaultIndex]))
		if !scanner.Scan() {
			return defaultIndex
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			return defaultIndex
		}
		n, err := strconv.Atoi(line)
		if err != nil || n < 1 || n > len(labels) {
			fmt.Fprintln(out, i18n.T("ui.plain.prompt.invalid_selection"))
			continue
		}
		return n - 1
	}
}

// ConfirmYesNo asks a yes/no question with a default answer. Enter (or EOF)
// keeps the default; unrecognized input re-prompts.
func ConfirmYesNo(scanner *bufio.Scanner, out io.Writer, label string, def bool) bool {
	suffix := i18n.T("ui.plain.prompt.yes_no_default_no")
	if def {
		suffix = i18n.T("ui.plain.prompt.yes_no_default_yes")
	}
	for {
		fmt.Fprintf(out, "%s %s ", label, suffix)
		if !scanner.Scan() {
			return def
		}
		switch decisionpolicy.LatinKeys(strings.TrimSpace(scanner.Text())) {
		case "":
			return def
		case "y", "yes":
			return true
		case "n", "no":
			return false
		default:
			fmt.Fprintln(out, i18n.T("ui.plain.prompt.invalid_selection"))
		}
	}
}
