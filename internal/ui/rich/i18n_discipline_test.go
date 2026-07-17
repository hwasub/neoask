package rich

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TUI17: Walk the rich UI source tree and assert that no Go source file
// contains an inline English literal for any of the canonical user-facing
// words. The exception list contains color names (lipgloss palette),
// framework names ("textinput"), and i18n-key tokens themselves.
//
// Detection: regex matches `"<exact word>` boundaries inside Go source. We
// allow any occurrence inside `i18n.T("...")` calls because the matcher
// targets bare quoted strings — a string containing a substring like "Run "
// or "Edit" must come from the en.json bundle.
func TestRichUIHasNoInlineUserFacingLiterals(t *testing.T) {
	t.Parallel()
	roots := []string{".", "screens"}
	// User-facing words that surface in the rich UI must not appear inline in
	// Go source files. ANY occurrence is a violation.
	forbidden := []string{
		"Run this command?",
		"Fill required values?",
		"Edit command",
		"Submit for safety check",
		"Ask model",
		"Ask a follow-up",
		"Cancel",
		"All values are required.",
		"Fill in values",
		"This command cannot be run.",
		"Dangerous command",
		"Really run this command?",
		"The command failed. What next?",
	}
	pattern := regexp.MustCompile(strings.Join(forbiddenAlts(forbidden), "|"))
	for _, root := range roots {
		err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() {
				return nil
			}
			if !strings.HasSuffix(path, ".go") {
				return nil
			}
			if strings.HasSuffix(path, "_test.go") {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if pattern.Match(data) {
				t.Errorf("inline user-facing literal in %s — must come from i18n bundle", path)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk: %v", err)
		}
	}
}

func forbiddenAlts(words []string) []string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = regexp.QuoteMeta(`"` + w)
	}
	return out
}
