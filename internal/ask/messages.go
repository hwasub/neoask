package ask

import (
	"strings"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/i18n"
)

func dryRunMessage(result *classifier.Result) string {
	if result == nil {
		return i18n.T("ui.plain.dry_run_notice")
	}
	return i18n.T("ui.plain.dry_run_notice_with_verdict", strings.ToLower(i18n.T("ui.shared.verdict.label."+string(result.Verdict))))
}
