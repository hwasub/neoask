package ask

import "github.com/sheeki03/neoask/internal/i18n"

// dryRunMessage returns the localized "(dry-run, not executed)" notice.
func dryRunMessage() string {
	return i18n.T("ui.plain.dry_run_notice")
}

// executedMessage returns the localized "Executed command : <cmd>" notice.
func executedMessage(command string) string {
	return i18n.T("ui.plain.executed_notice", command)
}
