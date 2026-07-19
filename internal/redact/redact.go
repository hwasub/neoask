package redact

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

type FindingKind string

const (
	FindingKnownPattern FindingKind = "known_pattern"
	FindingEnvironment  FindingKind = "environment_value"
	FindingHighEntropy  FindingKind = "high_entropy"
)

type Finding struct {
	Kind        FindingKind `json:"kind"`
	Confidence  string      `json:"confidence"`
	Start       int         `json:"start"`
	End         int         `json:"end"`
	Length      int         `json:"length"`
	Fingerprint string      `json:"fingerprint"`
	Masked      string      `json:"masked"`
	replacement string
}

type ScanResult struct {
	Redacted string    `json:"redacted"`
	Findings []Finding `json:"findings"`
}

type secretRule struct {
	pattern *regexp.Regexp
	replace func(string, string) string
}

var secretRules = []secretRule{
	{pattern: regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{12,}\b`)},
	{pattern: regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{12,}\b`)},
	{pattern: regexp.MustCompile(`\b(?:opai|or|oaik)-[A-Za-z0-9_-]{12,}\b`)},
	{
		pattern: regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{12,}\b`),
		replace: func(match, marker string) string { return match[:strings.IndexByte(match, ' ')+1] + marker },
	},
	{
		pattern: regexp.MustCompile(`\b(?:OPENAI_API_KEY|ANTHROPIC_API_KEY|OPENROUTER_API_KEY|[A-Z0-9_]*(?:TOKEN|SECRET|PASSWORD|API_KEY))\s*=\s*["']?[^"'\s]+["']?`),
		replace: preserveAssignment,
	},
	{
		pattern: regexp.MustCompile(`(?i)\b(?:api[_-]?key|token|secret|password)\s*[:=]\s*["']?[^"',\s}]+["']?`),
		replace: preserveAssignment,
	},
}

var envSensitiveKey = regexp.MustCompile(`(?i)(?:API_KEY|TOKEN|SECRET|PASSWORD)`)
var entropyCandidate = regexp.MustCompile(`[A-Za-z0-9_+/=.-]{24,}`)
var entropyAssignmentPrefix = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,31}$`)
var hexValue = regexp.MustCompile(`(?i)^[0-9a-f]+$`)
var uuidValue = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

type Env interface {
	Lookup(key string) (string, bool)
	Each(func(key, value string))
}

type osEnv struct{}

func (osEnv) Lookup(key string) (string, bool) { return os.LookupEnv(key) }
func (osEnv) Each(fn func(key, value string)) {
	for _, kv := range os.Environ() {
		eq := strings.IndexByte(kv, '=')
		if eq <= 0 {
			continue
		}
		fn(kv[:eq], kv[eq+1:])
	}
}

func OSEnv() Env { return osEnv{} }

type MapEnv map[string]string

func (m MapEnv) Lookup(key string) (string, bool) { v, ok := m[key]; return v, ok }
func (m MapEnv) Each(fn func(key, value string)) {
	for k, v := range m {
		fn(k, v)
	}
}

func Text(input string) string {
	return TextWithEnv(input, OSEnv())
}

func TextWithEnv(input string, env Env) string {
	return ScanWithEnv(input, env).Redacted
}

func TextWithApproved(input string, approvedFingerprints []string) string {
	return TextWithEnvAndApproved(input, OSEnv(), approvedFingerprints)
}

func TextWithEnvAndApproved(input string, env Env, approvedFingerprints []string) string {
	findings := scanFindings(input, env)
	approved := make(map[string]struct{}, len(approvedFingerprints))
	for _, fingerprint := range approvedFingerprints {
		approved[fingerprint] = struct{}{}
	}
	return applyFindings(input, findings, approved)
}

func Scan(input string) ScanResult {
	return ScanWithEnv(input, OSEnv())
}

func ScanWithEnv(input string, env Env) ScanResult {
	findings := scanFindings(input, env)
	return ScanResult{Redacted: applyFindings(input, findings, nil), Findings: findings}
}

func scanFindings(input string, env Env) []Finding {
	findings := knownFindings(input)
	findings = append(findings, environmentFindings(input, env, findings)...)
	findings = append(findings, entropyFindings(input, findings)...)
	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].Start == findings[j].Start {
			return findings[i].End > findings[j].End
		}
		return findings[i].Start < findings[j].Start
	})
	findings = removeOverlaps(findings)
	return findings
}

func knownFindings(input string) []Finding {
	var findings []Finding
	for _, rule := range secretRules {
		for _, loc := range rule.pattern.FindAllStringIndex(input, -1) {
			if overlapsAny(loc[0], loc[1], findings) {
				continue
			}
			value := input[loc[0]:loc[1]]
			marker := redactionMarker(value)
			replacement := marker
			if rule.replace != nil {
				replacement = rule.replace(value, marker)
			}
			findings = append(findings, newFinding(FindingKnownPattern, "high", loc[0], loc[1], value, replacement))
		}
	}
	return findings
}

func environmentFindings(input string, env Env, existing []Finding) []Finding {
	if env == nil {
		return nil
	}
	var findings []Finding
	env.Each(func(key, value string) {
		if len(value) < 8 || !envSensitiveKey.MatchString(key) {
			return
		}
		start := 0
		for {
			index := strings.Index(input[start:], value)
			if index < 0 {
				return
			}
			from := start + index
			to := from + len(value)
			if !overlapsAny(from, to, existing) && !overlapsAny(from, to, findings) {
				findings = append(findings, newFinding(FindingEnvironment, "high", from, to, value, redactionMarker(value)))
			}
			start = to
		}
	})
	return findings
}

func entropyFindings(input string, existing []Finding) []Finding {
	var findings []Finding
	for _, loc := range entropyCandidate.FindAllStringIndex(input, -1) {
		if overlapsAny(loc[0], loc[1], existing) {
			continue
		}
		value := input[loc[0]:loc[1]]
		if index := strings.IndexByte(value, '='); index > 0 && len(value)-index-1 >= 24 && entropyAssignmentPrefix.MatchString(value[:index]) {
			loc[0] += index + 1
			value = input[loc[0]:loc[1]]
		}
		if entropyExempt(value) || shannonEntropy(value) < 4.0 {
			continue
		}
		findings = append(findings, newFinding(FindingHighEntropy, "medium", loc[0], loc[1], value, redactionMarker(value)))
	}
	return findings
}

func entropyExempt(value string) bool {
	trimmed := strings.Trim(value, ".")
	if uuidValue.MatchString(trimmed) {
		return true
	}
	if hexValue.MatchString(trimmed) {
		switch len(trimmed) {
		case 32, 40, 64, 96, 128:
			return true
		}
	}
	lower := strings.ToLower(trimmed)
	return strings.HasPrefix(lower, "sha256-") || strings.HasPrefix(lower, "sha384-") || strings.HasPrefix(lower, "sha512-")
}

func shannonEntropy(value string) float64 {
	if value == "" {
		return 0
	}
	counts := make(map[byte]int)
	for index := 0; index < len(value); index++ {
		counts[value[index]]++
	}
	total := float64(len(value))
	entropy := 0.0
	for _, count := range counts {
		probability := float64(count) / total
		entropy -= probability * math.Log2(probability)
	}
	return entropy
}

func newFinding(kind FindingKind, confidence string, start, end int, value, replacement string) Finding {
	return Finding{
		Kind: kind, Confidence: confidence, Start: start, End: end,
		Length: len(value), Fingerprint: fingerprint(value), Masked: mask(value), replacement: replacement,
	}
}

func preserveAssignment(match, marker string) string {
	index := strings.IndexAny(match, "=:")
	if index < 0 {
		return marker
	}
	return strings.TrimRight(match[:index], " \t") + match[index:index+1] + marker
}

func redactionMarker(value string) string {
	return "[REDACTED_SECRET:" + fingerprint(value) + "]"
}

func fingerprint(value string) string {
	sum := sha256.Sum256([]byte(value))
	return "fp_" + hex.EncodeToString(sum[:4])
}

func mask(value string) string {
	if len(value) <= 8 {
		return strings.Repeat("*", len(value))
	}
	return value[:4] + "…" + value[len(value)-4:] + " (" + strconv.Itoa(len(value)) + ")"
}

func overlapsAny(start, end int, findings []Finding) bool {
	for _, finding := range findings {
		if start < finding.End && end > finding.Start {
			return true
		}
	}
	return false
}

func removeOverlaps(findings []Finding) []Finding {
	out := make([]Finding, 0, len(findings))
	for _, finding := range findings {
		if overlapsAny(finding.Start, finding.End, out) {
			continue
		}
		out = append(out, finding)
	}
	return out
}

func applyFindings(input string, findings []Finding, approved map[string]struct{}) string {
	if len(findings) == 0 {
		return input
	}
	var out strings.Builder
	start := 0
	for _, finding := range findings {
		out.WriteString(input[start:finding.Start])
		if _, ok := approved[finding.Fingerprint]; ok {
			out.WriteString(input[finding.Start:finding.End])
		} else {
			out.WriteString(finding.replacement)
		}
		start = finding.End
	}
	out.WriteString(input[start:])
	return out.String()
}

func TruncateUTF8(input string, maxBytes int) string {
	if maxBytes < 0 {
		return ""
	}
	if len(input) <= maxBytes {
		return input
	}
	cut := maxBytes
	for cut > 0 {
		r, size := utf8.DecodeLastRuneInString(input[:cut])
		if r != utf8.RuneError || size > 1 {
			break
		}
		cut--
	}
	return input[:cut]
}

func Unknown(value any) any {
	return UnknownWithEnv(value, OSEnv())
}

func UnknownWithEnv(value any, env Env) any {
	switch v := value.(type) {
	case nil:
		return nil
	case string:
		return TextWithEnv(v, env)
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = UnknownWithEnv(item, env)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, item := range v {
			out[k] = UnknownWithEnv(item, env)
		}
		return out
	case json.RawMessage:
		var any_ any
		if err := json.Unmarshal(v, &any_); err != nil {
			return v
		}
		redacted := UnknownWithEnv(any_, env)
		bytes, err := json.Marshal(redacted)
		if err != nil {
			return v
		}
		return json.RawMessage(bytes)
	default:
		return v
	}
}
