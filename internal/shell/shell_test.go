package shell

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDetectExecutionModeArgv(t *testing.T) {
	assert.Equal(t, ExecutionArgv, DetectExecutionMode("ls -la /tmp"))
	assert.Equal(t, ExecutionArgv, DetectExecutionMode("echo hello"))
}

func TestDetectExecutionModeShell(t *testing.T) {
	assert.Equal(t, ExecutionShell, DetectExecutionMode("ls | grep foo"))
	assert.Equal(t, ExecutionShell, DetectExecutionMode("a && b"))
	assert.Equal(t, ExecutionShell, DetectExecutionMode("a > b"))
	assert.Equal(t, ExecutionShell, DetectExecutionMode("echo $HOME"))
	assert.Equal(t, ExecutionShell, DetectExecutionMode("echo ${PATH}"))
	assert.Equal(t, ExecutionShell, DetectExecutionMode("echo $(date)"))
}

func TestParseSimpleArgv(t *testing.T) {
	argv, ok := ParseSimpleArgv("git status -s")
	require.True(t, ok)
	assert.Equal(t, "git", argv.Program)
	assert.Equal(t, []string{"status", "-s"}, argv.Args)
}

func TestParseSimpleArgvWithQuotes(t *testing.T) {
	argv, ok := ParseSimpleArgv(`echo "hello world" foo`)
	require.True(t, ok)
	assert.Equal(t, "echo", argv.Program)
	assert.Equal(t, []string{"hello world", "foo"}, argv.Args)
}

func TestParseSimpleArgvEmpty(t *testing.T) {
	_, ok := ParseSimpleArgv("   ")
	assert.False(t, ok)
}

func TestPlaceholderNamesInCommand(t *testing.T) {
	got := PlaceholderNamesInCommand("git checkout <BRANCH> && git push <REMOTE> <BRANCH>")
	assert.Equal(t, []string{"BRANCH", "REMOTE"}, got)
}

func TestPlaceholderNamesIgnoresLowercase(t *testing.T) {
	got := PlaceholderNamesInCommand("echo <branch>")
	assert.Empty(t, got)
}

func TestSubstitutePlaceholders(t *testing.T) {
	got := SubstitutePlaceholders("echo <NAME>", map[string]string{"NAME": "world"})
	assert.Equal(t, "echo world", got)
}

func TestSubstitutePlaceholdersQuotesUnsafe(t *testing.T) {
	got := SubstitutePlaceholders("echo <MSG>", map[string]string{"MSG": "hello world"})
	assert.Equal(t, "echo 'hello world'", got)
}

func TestSubstitutePlaceholdersEscapesQuote(t *testing.T) {
	got := SubstitutePlaceholders("echo <MSG>", map[string]string{"MSG": "it's"})
	assert.Equal(t, `echo 'it'\''s'`, got)
}

func TestSubstitutePlaceholdersLeavesMissingTokens(t *testing.T) {
	got := SubstitutePlaceholders("echo <NAME> <OTHER>", map[string]string{"NAME": "x"})
	assert.Equal(t, "echo x <OTHER>", got)
}

func TestQuoteValueSafeUnquoted(t *testing.T) {
	assert.Equal(t, "abc-1.2_3", QuoteValue("abc-1.2_3"))
	assert.Equal(t, "/usr/local/bin", QuoteValue("/usr/local/bin"))
}

func TestQuoteValueUnsafe(t *testing.T) {
	assert.Equal(t, "'hello world'", QuoteValue("hello world"))
}
