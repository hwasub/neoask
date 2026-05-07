package safety

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/sheeki03/neoask/internal/i18n"
)

// TirithProcessResult captures the wire output of a tirith subprocess
// invocation. ExitCode is `*int` because a process killed by a signal or
// aborted before exit has no exit code (TS: `null`); we preserve that.
type TirithProcessResult struct {
	Stdout   string
	Stderr   string
	ExitCode *int
	TimedOut bool
}

var (
	jsonUnsupportedRE = regexp.MustCompile(`(?i)unknown option|unknown flag|invalid option|--format`)
	warnTextRE        = regexp.MustCompile(`(?i)\bwarn(?:ing)?\b`)
	blockTextRE       = regexp.MustCompile(`(?i)\bblock(?:ed)?\b|\bdeny\b|\bdanger`)
	verdictNoiseRE    = regexp.MustCompile(`[\s_-]+`)
)

// ParseTirithResult turns a (`stdout`, `stderr`, `exitCode`, `timedOut`) tuple
// into a `SafetyCheckResult` with `Source="tirith"`. Behavior matches the TS
// `parseTirithResult` byte-for-byte (synonyms, ordering of heuristics).
func ParseTirithResult(result TirithProcessResult) SafetyCheckResult {
	if result.TimedOut {
		return SafetyCheckResult{
			Verdict: VerdictError,
			Source:  "tirith",
			Findings: []SafetyFinding{
				{
					RuleID:   "tirith_timeout",
					Severity: SeverityMedium,
					Title:    i18n.T("safety.tirith.timeout.title"),
					Message:  i18n.T("safety.tirith.timeout.message"),
				},
			},
		}
	}

	combined := strings.TrimSpace(result.Stdout + "\n" + result.Stderr)
	if jsonUnsupportedRE.MatchString(result.Stderr) {
		return tirithError(
			"tirith_json_unsupported",
			i18n.T("safety.tirith.json_unsupported.message"),
			result,
		)
	}

	stdoutTrim := strings.TrimSpace(result.Stdout)
	if strings.HasPrefix(stdoutTrim, "{") || strings.HasPrefix(stdoutTrim, "[") {
		if parsed, ok := parseJSONOutput(result.Stdout, result); ok {
			return parsed
		}
	}

	if warnTextRE.MatchString(combined) {
		return SafetyCheckResult{
			Verdict: VerdictWarn,
			Source:  "tirith",
			Findings: []SafetyFinding{
				textFinding("tirith_warning", SeverityMedium, i18n.T("safety.tirith.warning.title"), combined),
			},
		}
	}

	if blockTextRE.MatchString(combined) || (result.ExitCode != nil && *result.ExitCode == 1) {
		message := combined
		if message == "" {
			message = i18n.T("safety.tirith.block.message_default")
		}
		return SafetyCheckResult{
			Verdict: VerdictBlock,
			Source:  "tirith",
			Findings: []SafetyFinding{
				textFinding("tirith_block", SeverityHigh, i18n.T("safety.tirith.block.title"), message),
			},
		}
	}

	if result.ExitCode != nil && *result.ExitCode == 0 {
		return SafetyCheckResult{
			Verdict:  VerdictAllow,
			Source:   "tirith",
			Findings: []SafetyFinding{},
		}
	}

	message := combined
	if message == "" {
		message = i18n.T("safety.tirith.error.message_default")
	}
	return tirithError("tirith_error", message, result)
}

func parseJSONOutput(stdout string, raw TirithProcessResult) (SafetyCheckResult, bool) {
	var generic any
	if err := json.Unmarshal([]byte(stdout), &generic); err != nil {
		return SafetyCheckResult{}, false
	}

	var record map[string]any
	switch v := generic.(type) {
	case []any:
		record = map[string]any{"findings": v}
	case map[string]any:
		record = unwrapResultObject(v)
	default:
		return SafetyCheckResult{}, false
	}
	if record == nil {
		return SafetyCheckResult{}, false
	}

	findings := normalizeFindings(firstArray(record, []string{"findings", "issues", "violations", "rules", "diagnostics", "warnings"}))

	verdictKeys := []string{"verdict", "status", "result", "outcome"}
	var verdictValue any
	for _, key := range verdictKeys {
		if v, ok := record[key]; ok {
			verdictValue = v
			break
		}
	}
	verdict, ok := normalizeVerdict(verdictValue)
	if !ok {
		verdict, ok = inferVerdictFromJSON(record, findings, raw)
		if !ok {
			return SafetyCheckResult{}, false
		}
	}

	rawJSON, _ := json.Marshal(map[string]any{
		"stdout":   raw.Stdout,
		"stderr":   raw.Stderr,
		"exitCode": raw.ExitCode,
		"timedOut": raw.TimedOut,
	})

	if findings == nil {
		findings = []SafetyFinding{}
	}

	return SafetyCheckResult{
		Verdict:  verdict,
		Findings: findings,
		Source:   "tirith",
		Raw:      rawJSON,
	}, true
}

func normalizeVerdict(value any) (SafetyVerdict, bool) {
	s, ok := value.(string)
	if !ok {
		return "", false
	}
	normalized := verdictNoiseRE.ReplaceAllString(strings.ToLower(s), "")
	switch normalized {
	case "clean", "ok", "safe", "allow", "allowed", "pass", "passed":
		return VerdictAllow, true
	case "warn", "warning", "warnings", "caution":
		return VerdictWarn, true
	case "block", "blocked", "deny", "denied", "danger", "dangerous", "fail", "failed":
		return VerdictBlock, true
	case "error", "unsupported", "unknown":
		return VerdictError, true
	}
	return "", false
}

func normalizeFindings(value any) []SafetyFinding {
	arr, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]SafetyFinding, 0, len(arr))
	for index, finding := range arr {
		obj, ok := finding.(map[string]any)
		if !ok {
			continue
		}
		severity, _ := normalizeSeverity(obj["severity"])
		if severity == "" {
			severity = SeverityMedium
		}
		out = append(out, SafetyFinding{
			RuleID:   firstStringOr(obj, []string{"ruleId", "rule_id", "rule", "id", "code", "name"}, fmt.Sprintf("tirith_%d", index)),
			Severity: severity,
			Title:    firstStringOr(obj, []string{"title", "name", "summary"}, "tirith finding"),
			Message:  firstStringOr(obj, []string{"message", "description", "details", "reason"}, marshalForMessage(obj)),
		})
	}
	return out
}

func normalizeSeverity(value any) (SafetySeverity, bool) {
	s, ok := value.(string)
	if !ok {
		return "", false
	}
	switch strings.ToLower(s) {
	case "info":
		return SeverityInfo, true
	case "low":
		return SeverityLow, true
	case "medium":
		return SeverityMedium, true
	case "high":
		return SeverityHigh, true
	case "critical":
		return SeverityCritical, true
	}
	return "", false
}

func unwrapResultObject(record map[string]any) map[string]any {
	for _, key := range []string{"result", "check", "data", "output"} {
		nested, ok := record[key].(map[string]any)
		if !ok {
			continue
		}
		_, hasVerdict := nested["verdict"]
		_, hasStatus := nested["status"]
		_, hasResult := nested["result"]
		_, hasFindings := nested["findings"]
		_, hasIssues := nested["issues"]
		if hasVerdict || hasStatus || hasResult || hasFindings || hasIssues {
			return nested
		}
	}
	return record
}

func inferVerdictFromJSON(record map[string]any, findings []SafetyFinding, raw TirithProcessResult) (SafetyVerdict, bool) {
	if blocked, ok := record["blocked"].(bool); ok {
		if blocked {
			return VerdictBlock, true
		}
		if len(findings) > 0 {
			return VerdictWarn, true
		}
		return VerdictAllow, true
	}
	if allowed, ok := record["allowed"].(bool); ok {
		if !allowed {
			return VerdictBlock, true
		}
		if len(findings) > 0 {
			return VerdictWarn, true
		}
		return VerdictAllow, true
	}
	for _, f := range findings {
		if f.Severity == SeverityCritical || f.Severity == SeverityHigh {
			return VerdictBlock, true
		}
	}
	if len(findings) > 0 {
		return VerdictWarn, true
	}
	if raw.ExitCode != nil {
		switch *raw.ExitCode {
		case 0:
			return VerdictAllow, true
		case 1:
			return VerdictBlock, true
		}
	}
	return "", false
}

func firstArray(record map[string]any, keys []string) any {
	for _, key := range keys {
		if v, ok := record[key].([]any); ok {
			return v
		}
	}
	return nil
}

func firstStringOr(record map[string]any, keys []string, fallback string) string {
	for _, key := range keys {
		if s, ok := record[key].(string); ok {
			if strings.TrimSpace(s) != "" {
				return s
			}
		}
	}
	return fallback
}

func marshalForMessage(obj map[string]any) string {
	b, err := json.Marshal(obj)
	if err != nil {
		return ""
	}
	return string(b)
}

func textFinding(ruleID string, severity SafetySeverity, title, text string) SafetyFinding {
	message := text
	if message == "" {
		message = title
	}
	return SafetyFinding{
		RuleID:   ruleID,
		Severity: severity,
		Title:    title,
		Message:  message,
	}
}

func tirithError(ruleID, message string, raw TirithProcessResult) SafetyCheckResult {
	rawJSON, _ := json.Marshal(map[string]any{
		"stdout":   raw.Stdout,
		"stderr":   raw.Stderr,
		"exitCode": raw.ExitCode,
		"timedOut": raw.TimedOut,
	})
	return SafetyCheckResult{
		Verdict: VerdictError,
		Source:  "tirith",
		Findings: []SafetyFinding{
			{
				RuleID:   ruleID,
				Severity: SeverityMedium,
				Title:    i18n.T("safety.tirith.error.title"),
				Message:  message,
			},
		},
		Raw: rawJSON,
	}
}
