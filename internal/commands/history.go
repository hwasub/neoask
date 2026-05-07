package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/sheeki03/neoask/internal/config"
	apperrors "github.com/sheeki03/neoask/internal/errors"
	"github.com/sheeki03/neoask/internal/history"
	"github.com/sheeki03/neoask/internal/i18n"
	"github.com/sheeki03/neoask/internal/redact"
)

// HistoryOptions controls listing.
type HistoryOptions struct {
	Limit      int
	Since      string // ISO timestamp; entries before are filtered out.
	Grep       string // Case-insensitive substring on userPrompt.
	ConfigPath string
	Now        func() time.Time
}

// RunHistoryList renders the most-recent N entries (default 20).
func RunHistoryList(opts HistoryOptions, stdout, stderr io.Writer) error {
	cfg, err := config.Load(configPathOr(opts.ConfigPath))
	if err != nil {
		fmt.Fprintln(stderr, redact.Text(apperrors.FormatUserFacing(err)))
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

	entries, err := history.Read(cfg.History.Path)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return err
	}
	if len(entries) == 0 {
		fmt.Fprintln(stdout, i18n.T("history.empty"))
		return nil
	}

	var sinceTime time.Time
	if opts.Since != "" {
		t, err := parseSinceTimestamp(opts.Since)
		if err != nil {
			e := apperrors.Config("history.error.invalid_since", opts.Since)
			fmt.Fprintln(stderr, e.Error())
			return e
		}
		sinceTime = t
	}
	grep := strings.ToLower(opts.Grep)

	filtered := make([]history.Entry, 0, len(entries))
	for _, e := range entries {
		if !sinceTime.IsZero() {
			t, err := time.Parse(time.RFC3339Nano, e.Timestamp)
			if err != nil {
				continue
			}
			if t.Before(sinceTime) {
				continue
			}
		}
		if grep != "" && !strings.Contains(strings.ToLower(e.UserPrompt), grep) {
			continue
		}
		filtered = append(filtered, e)
	}

	if len(filtered) == 0 {
		fmt.Fprintln(stdout, i18n.T("history.error.no_entries_match"))
		return nil
	}

	// Take the last `limit` entries, render newest-first.
	if len(filtered) > limit {
		filtered = filtered[len(filtered)-limit:]
	}
	nowAt := now()
	for i := len(filtered) - 1; i >= 0; i-- {
		entry := filtered[i]
		when := FormatRelativeTime(entry.Timestamp, nowAt)
		shortID := entry.ID
		if len(shortID) > 8 {
			shortID = shortID[:8]
		}
		fmt.Fprintf(stdout, "%-12s  %s  %-11s %-7s %s\n",
			when,
			shortID,
			string(entry.Decision),
			entry.ResponseMode,
			truncate(entry.UserPrompt, 80),
		)
	}
	return nil
}

// RunHistoryShow renders one entry by ID.
func RunHistoryShow(opts HistoryOptions, id string, stdout, stderr io.Writer) error {
	cfg, err := config.Load(configPathOr(opts.ConfigPath))
	if err != nil {
		fmt.Fprintln(stderr, redact.Text(apperrors.FormatUserFacing(err)))
		return err
	}
	entries, err := history.Read(cfg.History.Path)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return err
	}
	for _, e := range entries {
		if e.ID == id {
			body, _ := json.MarshalIndent(e, "", "  ")
			fmt.Fprintln(stdout, redact.Text(string(body)))
			return nil
		}
	}
	fmt.Fprintln(stdout, i18n.T("history.error.no_entries_match"))
	return nil
}

// RunHistoryClear truncates the history file to empty.
func RunHistoryClear(opts HistoryOptions, stdout, stderr io.Writer) error {
	cfg, err := config.Load(configPathOr(opts.ConfigPath))
	if err != nil {
		fmt.Fprintln(stderr, redact.Text(apperrors.FormatUserFacing(err)))
		return err
	}
	if err := os.WriteFile(cfg.History.Path, []byte{}, 0o600); err != nil {
		fmt.Fprintln(stderr, err.Error())
		return err
	}
	fmt.Fprintln(stdout, i18n.T("history.relative.now"))
	// Best-effort message; specific success string lives in i18n if needed.
	return nil
}

// FormatRelativeTime mirrors the TS formatRelativeTime, with day/yesterday
// support added per the S6 spec ("yesterday", "2 minutes ago", etc.).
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

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	if max <= 1 {
		return string([]rune(s)[:1])
	}
	return s[:max-1] + "…"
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
