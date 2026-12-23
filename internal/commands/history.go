package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/hwasub/neoask/internal/config"
	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/history"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/redact"
	"github.com/hwasub/neoask/internal/ui"
)

// HistoryOptions controls listing.
type HistoryOptions struct {
	Limit      int
	Since      string // ISO timestamp; entries before are filtered out.
	Grep       string // Case-insensitive substring on userPrompt.
	Styled     bool
	ConfigPath string
	Now        func() time.Time
}

// RunHistoryList renders the most-recent N entries (default 20).
func RunHistoryList(opts HistoryOptions, stdout, stderr io.Writer) error {
	cfg, err := config.Load(configPathOr(opts.ConfigPath))
	if err != nil {
		return err
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = 20
	}

	var sinceTime time.Time
	if opts.Since != "" {
		t, err := parseSinceTimestamp(opts.Since)
		if err != nil {
			return apperrors.Usage("history.error.invalid_since", opts.Since)
		}
		sinceTime = t
	}
	grep := strings.ToLower(opts.Grep)

	nowAt := now()
	var rows []ui.HistoryRow
	report, err := history.ScanNewest(cfg.History.Path, func(entry history.Entry) bool {
		if !sinceTime.IsZero() {
			t, err := time.Parse(time.RFC3339Nano, entry.Timestamp)
			if err != nil || t.Before(sinceTime) {
				return true
			}
		}
		if grep != "" && !strings.Contains(strings.ToLower(entry.UserPrompt), grep) {
			return true
		}
		rows = append(rows, ui.HistoryRow{
			When:     FormatRelativeTime(entry.Timestamp, nowAt),
			ID:       shortHistoryID(entry.ID),
			Decision: formatHistoryDecision(entry.Decision),
			Mode:     entry.ResponseMode,
			Prompt:   truncate(entry.UserPrompt, 80),
			Tone:     decisionTone(entry.Decision),
		})
		return len(rows) < limit
	})
	if err := checkHistoryRead(report, err, stderr); err != nil {
		return err
	}
	switch {
	case report.Valid == 0 && report.Skipped == 0:
		fmt.Fprintln(stdout, i18n.T("history.empty"))
	case len(rows) == 0:
		fmt.Fprintln(stdout, i18n.T("history.error.no_entries_match"))
	default:
		fmt.Fprintln(stdout, ui.RenderHistoryTable(rows, opts.Styled))
	}
	return nil
}

func checkHistoryRead(report history.ScanReport, err error, stderr io.Writer) error {
	if err != nil {
		return apperrors.Config("history.error.read_failed", redact.Text(err.Error())).WithCause(err)
	}
	if report.Skipped > 0 {
		fmt.Fprintln(stderr, i18n.T("history.warning.skipped", report.Skipped, report.FirstInvalidLine, report.FirstInvalidFile))
	}
	return nil
}

func decisionTone(decision history.Decision) string {
	switch decision {
	case history.DecisionRan:
		return "ok"
	case history.DecisionBlocked:
		return "danger"
	case history.DecisionCancelled:
		return "muted"
	default:
		return ""
	}
}

// RunHistoryShow renders one entry by ID or unambiguous prefix.
func RunHistoryShow(opts HistoryOptions, id string, stdout, stderr io.Writer) error {
	cfg, err := config.Load(configPathOr(opts.ConfigPath))
	if err != nil {
		return err
	}
	var match history.Entry
	matches := 0
	report, err := history.ScanNewest(cfg.History.Path, func(entry history.Entry) bool {
		if historyIDMatches(entry.ID, id) {
			matches++
			match = entry
		}
		return matches < 2
	})
	if err := checkHistoryRead(report, err, stderr); err != nil {
		return err
	}
	switch matches {
	case 0:
		return apperrors.Usage("history.error.not_found", id)
	case 1:
		body, _ := json.MarshalIndent(match, "", "  ")
		fmt.Fprintln(stdout, redact.Text(string(body)))
		return nil
	default:
		return apperrors.Usage("history.error.ambiguous_id", id)
	}
}

// RunHistoryClear removes every recorded history entry.
func RunHistoryClear(opts HistoryOptions, stdout, _ io.Writer) error {
	cfg, err := config.Load(configPathOr(opts.ConfigPath))
	if err != nil {
		return err
	}
	if err := history.Clear(cfg.History.Path); err != nil {
		return apperrors.Config("history.error.clear_failed", err).WithCause(err)
	}
	fmt.Fprintln(stdout, i18n.T("history.clear.success"))
	return nil
}

// FormatRelativeTime returns a humanized "2 minutes ago" / "yesterday" /
// "3 days ago" string for the given RFC3339Nano timestamp.
func FormatRelativeTime(timestamp string, now time.Time) string {
	then, err := time.Parse(time.RFC3339Nano, timestamp)
	if err != nil {
		return i18n.T("history.relative.unknown")
	}
	delta := now.Sub(then)
	if delta < 0 {
		delta = 0
	}
	seconds := int(delta.Seconds())
	if seconds < 5 {
		return i18n.T("history.relative.now")
	}
	if seconds < 60 {
		return i18n.T("history.relative.seconds", seconds)
	}
	minutes := seconds / 60
	if minutes < 2 {
		return i18n.T("history.relative.minute")
	}
	if minutes < 60 {
		return i18n.T("history.relative.minutes", minutes)
	}
	hours := minutes / 60
	if hours < 2 {
		return i18n.T("history.relative.hour")
	}
	if hours < 24 {
		return i18n.T("history.relative.hours", hours)
	}
	days := hours / 24
	if days < 2 {
		return i18n.T("history.relative.yesterday")
	}
	if days < 7 {
		return i18n.T("history.relative.days", days)
	}
	weeks := days / 7
	if weeks < 5 {
		return i18n.T("history.relative.weeks", weeks)
	}
	months := days / 30
	if months < 12 {
		return i18n.T("history.relative.months", months)
	}
	years := days / 365
	return i18n.T("history.relative.years", years)
}

func formatHistoryDecision(decision history.Decision) string {
	switch decision {
	case history.DecisionRan:
		return i18n.T("history.decision.ran")
	case history.DecisionCancelled:
		return i18n.T("history.decision.cancelled")
	case history.DecisionBlocked:
		return i18n.T("history.decision.blocked")
	case history.DecisionFollowedUp:
		return i18n.T("history.decision.followed_up")
	case history.DecisionEdited:
		return i18n.T("history.decision.edited")
	case history.DecisionAnswered:
		return i18n.T("history.decision.answered")
	default:
		return string(decision)
	}
}

func shortHistoryID(id string) string {
	if uuidPart := trailingUUID(id); uuidPart != "" {
		return uuidPart[:8]
	}
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func historyIDMatches(entryID, query string) bool {
	if query == "" {
		return false
	}
	if entryID == query {
		return true
	}
	if len(query) < 8 {
		return false
	}
	if strings.HasPrefix(entryID, query) {
		return true
	}
	if uuidPart := trailingUUID(entryID); uuidPart != "" {
		return strings.HasPrefix(uuidPart, query)
	}
	return false
}

func trailingUUID(id string) string {
	if len(id) < 36 {
		return ""
	}
	candidate := id[len(id)-36:]
	if looksLikeUUID(candidate) {
		return candidate
	}
	return ""
}

func looksLikeUUID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i, r := range value {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
				return false
			}
		}
	}
	return true
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return redact.TruncateUTF8(s, max-len("…")) + "…"
}

// parseSinceTimestamp accepts RFC3339(Nano) or `YYYY-MM-DD`.
func parseSinceTimestamp(raw string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, nil
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("invalid timestamp")
}
