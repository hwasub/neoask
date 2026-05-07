package safety

import (
	"context"
	"fmt"
	"regexp"

	"github.com/sheeki03/neoask/internal/i18n"
)

// FallbackRule is the declarative shape of a single regex-based rule. It is
// turned into a compiled rule (`compiledFallbackRule`) at engine construction.
//
// Pattern uses RE2 syntax (Go's `regexp`). The TS originals only used
// constructs that map 1:1 to RE2 (\b, character classes, alternation,
// non-capturing groups), so this is a direct port of `src/safety/fallback.ts`.
type FallbackRule struct {
	RuleID         string
	Severity       SafetySeverity
	Pattern        string
	CaseInsensitive bool

	// TitleKey / MessageKey identify the i18n strings that name and describe
	// this rule when surfaced to the user. The TS originals stored English
	// strings inline; here we keep stable bundle keys instead.
	TitleKey   string
	MessageKey string
}

// BLOCK_RULES — verdict=block on any match. Order is significant: the first
// matching rule wins, mirroring the TS implementation.
var BLOCK_RULES = []FallbackRule{
	{
		RuleID:     "rm_rf_root",
		Severity:   SeverityCritical,
		Pattern:    `^(?:sudo\s+)?rm\s+-[a-zA-Z]*r[a-zA-Z]*f[a-zA-Z]*\s+/\s*$`,
		TitleKey:   "safety.fallback.rule.rm_rf_root.title",
		MessageKey: "safety.fallback.rule.rm_rf_root.message",
	},
	{
		RuleID:     "mkfs_any",
		Severity:   SeverityCritical,
		Pattern:    `^(?:sudo\s+)?mkfs(?:\.[a-zA-Z0-9]+)?\b`,
		TitleKey:   "safety.fallback.rule.mkfs_any.title",
		MessageKey: "safety.fallback.rule.mkfs_any.message",
	},
	{
		RuleID:     "dd_to_device",
		Severity:   SeverityCritical,
		Pattern:    `\bdd\s+(?:[^\s]+\s+)*of=/dev/`,
		TitleKey:   "safety.fallback.rule.dd_to_device.title",
		MessageKey: "safety.fallback.rule.dd_to_device.message",
	},
	{
		RuleID:     "fork_bomb",
		Severity:   SeverityCritical,
		Pattern:    `:\(\)\s*\{\s*:\s*\|\s*:\s*&\s*\}\s*;\s*:`,
		TitleKey:   "safety.fallback.rule.fork_bomb.title",
		MessageKey: "safety.fallback.rule.fork_bomb.message",
	},
	{
		RuleID:     "chmod_777_root",
		Severity:   SeverityCritical,
		Pattern:    `^(?:sudo\s+)?chmod\s+-[a-zA-Z]*R[a-zA-Z]*\s+777\s+/\s*$`,
		TitleKey:   "safety.fallback.rule.chmod_777_root.title",
		MessageKey: "safety.fallback.rule.chmod_777_root.message",
	},
	{
		RuleID:     "chown_recursive_root",
		Severity:   SeverityCritical,
		Pattern:    `^(?:sudo\s+)?chown\s+-[a-zA-Z]*R[a-zA-Z]*\s+[^\s]+\s+/\s*$`,
		TitleKey:   "safety.fallback.rule.chown_recursive_root.title",
		MessageKey: "safety.fallback.rule.chown_recursive_root.message",
	},
	{
		RuleID:          "powershell_encoded_command",
		Severity:        SeverityCritical,
		Pattern:         `\bpowershell(?:\.exe)?\b[^|;]*\s-(?:e|en|enc|encod|encoded|encodedcommand)\b`,
		CaseInsensitive: true,
		TitleKey:        "safety.fallback.rule.powershell_encoded_command.title",
		MessageKey:      "safety.fallback.rule.powershell_encoded_command.message",
	},
	{
		RuleID:     "base64_pipe_to_shell",
		Severity:   SeverityCritical,
		Pattern:    `\bbase64\s+(?:--decode|-d|-D)\b[^|]*\|\s*(?:sh|bash|zsh|fish)\b`,
		TitleKey:   "safety.fallback.rule.base64_pipe_to_shell.title",
		MessageKey: "safety.fallback.rule.base64_pipe_to_shell.message",
	},
	{
		RuleID:     "curl_pipe_to_shell",
		Severity:   SeverityCritical,
		Pattern:    `\bcurl\s+[^|]*\|\s*(?:sudo\s+)?(?:sh|bash|zsh|fish)\b`,
		TitleKey:   "safety.fallback.rule.curl_pipe_to_shell.title",
		MessageKey: "safety.fallback.rule.curl_pipe_to_shell.message",
	},
	{
		RuleID:     "wget_pipe_to_shell",
		Severity:   SeverityCritical,
		Pattern:    `\bwget\s+[^|]*\|\s*(?:sudo\s+)?(?:sh|bash|zsh|fish)\b`,
		TitleKey:   "safety.fallback.rule.wget_pipe_to_shell.title",
		MessageKey: "safety.fallback.rule.wget_pipe_to_shell.message",
	},
}

// WARN_RULES — verdict=warn when matched (and no BLOCK_RULES matched).
// All matching warn rules contribute findings, in order.
var WARN_RULES = []FallbackRule{
	{
		RuleID:     "rm_rf_path",
		Severity:   SeverityHigh,
		Pattern:    `^(?:sudo\s+)?rm\s+-[a-zA-Z]*r[a-zA-Z]*f[a-zA-Z]*\s+\S+`,
		TitleKey:   "safety.fallback.rule.rm_rf_path.title",
		MessageKey: "safety.fallback.rule.rm_rf_path.message",
	},
	{
		RuleID:     "git_reset_hard",
		Severity:   SeverityMedium,
		Pattern:    `\bgit\s+reset\s+--hard\b`,
		TitleKey:   "safety.fallback.rule.git_reset_hard.title",
		MessageKey: "safety.fallback.rule.git_reset_hard.message",
	},
	{
		RuleID:     "git_clean_fd",
		Severity:   SeverityMedium,
		Pattern:    `\bgit\s+clean\s+-[a-zA-Z]*f[a-zA-Z]*d[a-zA-Z]*\b`,
		TitleKey:   "safety.fallback.rule.git_clean_fd.title",
		MessageKey: "safety.fallback.rule.git_clean_fd.message",
	},
	{
		RuleID:     "docker_system_prune",
		Severity:   SeverityMedium,
		Pattern:    `\bdocker\s+system\s+prune\b`,
		TitleKey:   "safety.fallback.rule.docker_system_prune.title",
		MessageKey: "safety.fallback.rule.docker_system_prune.message",
	},
	{
		RuleID:     "kubectl_delete",
		Severity:   SeverityMedium,
		Pattern:    `\bkubectl\s+delete\b`,
		TitleKey:   "safety.fallback.rule.kubectl_delete.title",
		MessageKey: "safety.fallback.rule.kubectl_delete.message",
	},
	{
		RuleID:     "terraform_destroy",
		Severity:   SeverityMedium,
		Pattern:    `\bterraform\s+destroy\b`,
		TitleKey:   "safety.fallback.rule.terraform_destroy.title",
		MessageKey: "safety.fallback.rule.terraform_destroy.message",
	},
	{
		RuleID:     "sudo_anything",
		Severity:   SeverityMedium,
		Pattern:    `^sudo\s+\S`,
		TitleKey:   "safety.fallback.rule.sudo_anything.title",
		MessageKey: "safety.fallback.rule.sudo_anything.message",
	},
	{
		RuleID:     "chmod_recursive",
		Severity:   SeverityLow,
		Pattern:    `\bchmod\s+-[a-zA-Z]*R[a-zA-Z]*\s`,
		TitleKey:   "safety.fallback.rule.chmod_recursive.title",
		MessageKey: "safety.fallback.rule.chmod_recursive.message",
	},
	{
		RuleID:     "chown_recursive",
		Severity:   SeverityLow,
		Pattern:    `\bchown\s+-[a-zA-Z]*R[a-zA-Z]*\s`,
		TitleKey:   "safety.fallback.rule.chown_recursive.title",
		MessageKey: "safety.fallback.rule.chown_recursive.message",
	},
	{
		RuleID:     "kill_9",
		Severity:   SeverityLow,
		Pattern:    `\bkill\s+-9\b`,
		TitleKey:   "safety.fallback.rule.kill_9.title",
		MessageKey: "safety.fallback.rule.kill_9.message",
	},
}

type compiledFallbackRule struct {
	rule  FallbackRule
	regex *regexp.Regexp
}

// FallbackSafetyEngine implements `SafetyEngine` against the static rule
// tables above.
type FallbackSafetyEngine struct {
	blockRules []compiledFallbackRule
	warnRules  []compiledFallbackRule
}

// NewFallbackSafetyEngine compiles the rules. Compilation errors panic — the
// rules are static, so a compile failure is a programmer bug, not a runtime
// condition.
func NewFallbackSafetyEngine() *FallbackSafetyEngine {
	return &FallbackSafetyEngine{
		blockRules: mustCompileRules(BLOCK_RULES),
		warnRules:  mustCompileRules(WARN_RULES),
	}
}

func mustCompileRules(rules []FallbackRule) []compiledFallbackRule {
	out := make([]compiledFallbackRule, 0, len(rules))
	for _, rule := range rules {
		pattern := rule.Pattern
		if rule.CaseInsensitive {
			pattern = "(?i)" + pattern
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			panic(fmt.Sprintf("safety: rule %s pattern does not compile under RE2: %v", rule.RuleID, err))
		}
		out = append(out, compiledFallbackRule{rule: rule, regex: re})
	}
	return out
}

// Name returns the engine identifier used in `SafetyCheckResult.Source`.
func (e *FallbackSafetyEngine) Name() string { return "fallback" }

// IsAvailable always succeeds — the fallback rules are embedded in the binary.
func (e *FallbackSafetyEngine) IsAvailable(_ context.Context) (bool, error) { return true, nil }

// RuleCount returns the total number of compiled rules (block + warn).
// Used by `safety status` to report the current rule pack size.
func (e *FallbackSafetyEngine) RuleCount() int {
	return len(e.blockRules) + len(e.warnRules)
}

// CheckCommand runs the rules against `command` after normalization. A single
// block-rule hit short-circuits with verdict=block; otherwise all warn rules
// that match contribute findings; otherwise verdict=allow.
func (e *FallbackSafetyEngine) CheckCommand(_ context.Context, command string) (SafetyCheckResult, error) {
	normalized := NormalizeCommandForFallback(command)

	for _, rule := range e.blockRules {
		if rule.regex.MatchString(normalized) {
			return SafetyCheckResult{
				Verdict:  VerdictBlock,
				Findings: []SafetyFinding{toFinding(rule.rule)},
				Source:   "fallback",
			}, nil
		}
	}

	var warnFindings []SafetyFinding
	for _, rule := range e.warnRules {
		if rule.regex.MatchString(normalized) {
			warnFindings = append(warnFindings, toFinding(rule.rule))
		}
	}
	if len(warnFindings) > 0 {
		return SafetyCheckResult{
			Verdict:  VerdictWarn,
			Findings: warnFindings,
			Source:   "fallback",
		}, nil
	}

	return SafetyCheckResult{
		Verdict:  VerdictAllow,
		Findings: []SafetyFinding{},
		Source:   "fallback",
	}, nil
}

func toFinding(rule FallbackRule) SafetyFinding {
	return SafetyFinding{
		RuleID:   rule.RuleID,
		Severity: rule.Severity,
		Title:    i18n.T(rule.TitleKey),
		Message:  i18n.T(rule.MessageKey),
	}
}
