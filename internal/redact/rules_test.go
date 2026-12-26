package redact

import (
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// ruleFragments are pieces that the rules react to, plus separators that end
// or extend a match.
var ruleFragments = strings.Split("-----BEGIN RSA PRIVATE KEY-----|-----END RSA PRIVATE KEY-----|sk-|sk-ant-|or-|opai-|oaik-|AKIA|ASIA|"+
	"ghp_|github_pat_|glpat-|npm_|hf_|xoxb-|AIza|rk_live_|sk_test_|eyJ|eyJhbGciOiJI|Bearer |bearer|Authorization: Basic |authorization|"+
	"https://|postgres://|1http://|://|user:|:pw@|@|curl -u |curl|--user=|mysql -p|mariadb|sshpass -p |redis-cli -a |api_key|API-KEY|apikey|"+
	"access_key_id|private-key|secret_key|key|token|Token|secret|passwd|password|PASSPHRASE|passw|=|==|:=|: |:|\"|'|\\\"|\\|,|}| |\n|\t|;|"+
	"-|_|.|/|+|a|Z|9|abcdefghijkl|ABCDEFGHIJKLMNOP|0123456789abcdef|$TOKEN|<KEY>|é|\u017f|\u212a|\u0130|\xff", "|")

func requireSameMatches(t *testing.T, input string) {
	t.Helper()
	scanned := newScannedText(input)
	for _, rule := range secretRules {
		require.Equal(t, rule.full().FindAllStringSubmatchIndex(input, -1), rule.find(scanned), "rule %s on %q", rule.full(), input)
	}
}

func TestRulesFindWhatTheirPatternsMatch(t *testing.T) {
	for _, input := range []string{
		"", "token", "token=", "a.b-token=abc", "-password=abc", "\u017f password=abc", "to\u212aen=abc", "pa\u017f\u017fword=abc",
		`token="a"-secret='b'x_key:c`, "monkey keyboard key=1 key=2", "1http://u:p@h", "1.http://u:p@h", "_http://u:p@h", "http://a:b@http://c:d@e",
		"task-abcdefghijklmsk-abcdefghijklm sk-abcdefghijklm", "for-abcdefghijklmnop or-abcdefghijklmnop",
	} {
		requireSameMatches(t, input)
	}
	random := rand.New(rand.NewPCG(1, 2))
	for range 1500 {
		var input strings.Builder
		for range 1 + random.IntN(14) {
			input.WriteString(ruleFragments[random.IntN(len(ruleFragments))])
		}
		requireSameMatches(t, input.String())
	}
}

func FuzzRulesFindWhatTheirPatternsMatch(f *testing.F) {
	for _, fragment := range ruleFragments {
		f.Add(fragment + "=abcdefghijklmnop")
	}
	f.Fuzz(requireSameMatches)
}

func TestEntropyCandidatesAreWholeRuns(t *testing.T) {
	candidate := regexp.MustCompile(`[A-Za-z0-9_+/=.-]{24,}`)
	const secret = "q9Xv3LmP7tRz2KdW8sYb5NcF"
	for _, input := range []string{secret, "a " + secret, secret + "\n" + secret + "é", "é" + secret[:23] + " " + secret, "KEY=" + secret} {
		var want []string
		for _, value := range candidate.FindAllString(input, -1) {
			want = append(want, strings.TrimPrefix(value, "KEY="))
		}
		var got []string
		for _, finding := range entropyFindings(input, new(coverage)) {
			got = append(got, input[finding.Start:finding.End])
		}
		require.Equal(t, want, got, "%q", input)
	}
}

// Repeated openings must not make every attempt read the rest of the input, and
// many findings must not be compared with each other.
func TestScanHandlesRepetitiveInput(t *testing.T) {
	for _, opening := range []string{"eyJ-", "curl ", `token:\"`, "token='", "key", "key=1 ", "a://", "a.", "sk-", "bearer "} {
		input := strings.Repeat(opening, (128<<10)/len(opening))
		start := time.Now()
		ScanWithEnv(input, nil)
		require.Less(t, time.Since(start), 10*time.Second, "%q", opening)
	}
}

func BenchmarkScan(b *testing.B) {
	line := "2026-01-02T03:04:05Z INFO task-runner loaded key config from https://example.com/api/v1/users status=200\n"
	input := strings.Repeat(line, (64<<10)/len(line))
	b.SetBytes(int64(len(input)))
	for b.Loop() {
		ScanWithEnv(input, OSEnv())
	}
}
