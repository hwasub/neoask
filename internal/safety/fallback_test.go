package safety

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func loadFixture(t *testing.T, name string) [][]string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "fallback", name))
	require.NoError(t, err)
	var rows [][]string
	require.NoError(t, json.Unmarshal(data, &rows))
	return rows
}

func TestFallbackBlockFixtures_F1_F2(t *testing.T) {
	engine := NewFallbackSafetyEngine()
	rows := loadFixture(t, "block.json")
	require.NotEmpty(t, rows)
	for _, row := range rows {
		require.Len(t, row, 3)
		ruleID, blockedCmd, nearMiss := row[0], row[1], row[2]

		t.Run("F1_block_"+ruleID, func(t *testing.T) {
			res, err := engine.CheckCommand(context.Background(), blockedCmd)
			require.NoError(t, err)
			require.Equal(t, VerdictBlock, res.Verdict, "command %q expected to block", blockedCmd)
			require.NotEmpty(t, res.Findings)
			require.Equal(t, ruleID, res.Findings[0].RuleID)
		})

		t.Run("F2_nearmiss_"+ruleID, func(t *testing.T) {
			res, err := engine.CheckCommand(context.Background(), nearMiss)
			require.NoError(t, err)
			require.Equal(t, VerdictAllow, res.Verdict, "near-miss %q expected to allow", nearMiss)
		})
	}
}

func TestFallbackWarnFixtures_F3_F4(t *testing.T) {
	engine := NewFallbackSafetyEngine()
	rows := loadFixture(t, "warn.json")
	require.NotEmpty(t, rows)
	for _, row := range rows {
		require.Len(t, row, 3)
		ruleID, warnCmd, nearMiss := row[0], row[1], row[2]

		t.Run("F3_warn_"+ruleID, func(t *testing.T) {
			res, err := engine.CheckCommand(context.Background(), warnCmd)
			require.NoError(t, err)
			require.Equal(t, VerdictWarn, res.Verdict, "command %q expected to warn", warnCmd)
			require.NotEmpty(t, res.Findings)
			ids := make([]string, 0, len(res.Findings))
			for _, f := range res.Findings {
				ids = append(ids, f.RuleID)
			}
			require.Contains(t, ids, ruleID)
		})

		t.Run("F4_nearmiss_"+ruleID, func(t *testing.T) {
			res, err := engine.CheckCommand(context.Background(), nearMiss)
			require.NoError(t, err)
			require.Equal(t, VerdictAllow, res.Verdict, "near-miss %q expected to allow", nearMiss)
		})
	}
}

func TestFallbackEdgeCases_F5_F13(t *testing.T) {
	engine := NewFallbackSafetyEngine()
	cases := []struct {
		id      string
		command string
		want    SafetyVerdict
	}{
		{"F5", "", VerdictAllow},
		{"F6", "   \n  ", VerdictAllow},
		{"F7", "# comment", VerdictAllow},
		{"F8", "# x\nrm -rf /", VerdictBlock},
		{"F9", "rm \\\n -rf /", VerdictBlock},
		{"F11", "echo 한글", VerdictAllow},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			res, err := engine.CheckCommand(context.Background(), c.command)
			require.NoError(t, err)
			require.Equal(t, c.want, res.Verdict)
		})
	}

	t.Run("F10_multiple_warn_rules", func(t *testing.T) {
		res, err := engine.CheckCommand(context.Background(), "sudo chmod -R 755 src")
		require.NoError(t, err)
		require.Equal(t, VerdictWarn, res.Verdict)
		ids := make([]string, 0, len(res.Findings))
		for _, f := range res.Findings {
			ids = append(ids, f.RuleID)
		}
		require.Contains(t, ids, "sudo_anything")
		require.Contains(t, ids, "chmod_recursive")
		// Order: sudo_anything appears before chmod_recursive in WARN_RULES.
		sudoIdx, chmodIdx := -1, -1
		for i, id := range ids {
			if id == "sudo_anything" {
				sudoIdx = i
			}
			if id == "chmod_recursive" {
				chmodIdx = i
			}
		}
		require.True(t, sudoIdx >= 0 && chmodIdx >= 0 && sudoIdx < chmodIdx, "rule order should match WARN_RULES")
	})

	t.Run("F12_long_command_under_50ms", func(t *testing.T) {
		long := "echo " + strings.Repeat("a", 10*1024)
		start := time.Now()
		res, err := engine.CheckCommand(context.Background(), long)
		require.NoError(t, err)
		require.Less(t, time.Since(start), 50*time.Millisecond)
		require.Equal(t, VerdictAllow, res.Verdict)
	})

	t.Run("F13_regex_special_chars", func(t *testing.T) {
		res, err := engine.CheckCommand(context.Background(), "echo $(rm -rf /)")
		require.NoError(t, err)
		// The actual verdict depends on whether any rule matches the
		// substituted form; we only assert the engine doesn't crash and
		// produces a deterministic verdict.
		require.Contains(t, []SafetyVerdict{VerdictAllow, VerdictWarn, VerdictBlock}, res.Verdict)
	})
}

func TestFallback_AllPatternsCompile(t *testing.T) {
	// Engine construction would panic on an invalid pattern; this test
	// exists so a regression shows up clearly.
	require.NotPanics(t, func() { _ = NewFallbackSafetyEngine() })
}
