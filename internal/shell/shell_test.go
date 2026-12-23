package shell

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlanExecutionSplitsPlainCommands(t *testing.T) {
	for command, want := range map[string]Argv{
		"git status -s":         {Program: "git", Args: []string{"status", "-s"}},
		`git commit -m "a b" c`: {Program: "git", Args: []string{"commit", "-m", "a b", "c"}},
	} {
		mode, argv, ok := PlanExecution(command)
		require.True(t, ok, command)
		assert.Equal(t, ExecutionArgv, mode, command)
		assert.Equal(t, want, argv, command)
	}
}

func TestPlanExecutionKeepsShellSyntaxInShell(t *testing.T) {
	for _, command := range []string{"ls | grep foo", "a && b", "a > b", "echo $HOME", "echo ${PATH}", "echo $(date)"} {
		mode, _, ok := PlanExecution(command)
		assert.False(t, ok, command)
		assert.Equal(t, ExecutionShell, mode, command)
	}
}

func TestPlanExecutionRejectsBlankCommand(t *testing.T) {
	_, _, ok := PlanExecution("   ")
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

func TestQuoteValueEscapesQuote(t *testing.T) {
	assert.Equal(t, `'it'\''s'`, quoteValueFor("linux", "it's"))
	assert.Equal(t, `'it''s'`, quoteValueFor("windows", "it's"))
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

func TestPlanExecutionKeepsArgvForStaticCommands(t *testing.T) {
	cases := map[string][]string{
		`git commit -m ""`:                {"git", "commit", "-m", ""},
		`sed -i '' 's/a/b/' f`:            {"sed", "-i", "", "s/a/b/", "f"},
		`grep 'a\.b*' "x | y" f`:          {"grep", `a\.b*`, "x | y", "f"},
		`echo a"b c"'d'`:                  {"echo", "ab cd"},
		`git log --format=%H --since=2.d`: {"git", "log", "--format=%H", "--since=2.d"},
	}
	for command, want := range cases {
		mode, argv, ok := planExecutionFor("linux", command)
		require.Truef(t, ok, command)
		assert.Equal(t, ExecutionArgv, mode, command)
		assert.Equal(t, want, append([]string{argv.Program}, argv.Args...), command)
	}
}

func TestPlanExecutionUsesShellWhenTheShellMatters(t *testing.T) {
	for _, command := range []string{
		"ls *.go", "ls file?.txt", "ls [ab].txt", "ls ~", "ls ~/x", "echo {a,b}", "sleep 1 &", "echo `date`",
		"FOO=1 env", "cd /tmp", "export A=b", "source x.sh", "echo a\necho b", "echo hi # note", "ls;",
		`echo "abc`, `echo a\ b`, `echo "$HOME"`, `echo $'a\n'`, "(ls)", "! true", "time ls", "cat <<< x",
		"git checkout <BRANCH>",
	} {
		mode, _, ok := planExecutionFor("linux", command)
		assert.Equal(t, ExecutionShell, mode, command)
		assert.False(t, ok, command)
	}
}

func TestPlanExecutionOnWindows(t *testing.T) {
	for _, command := range []string{
		"dir", "Get-ChildItem -Force", "echo %PATH%", `type C:\a.txt`, "DEL x", "Get-Date", "where git", "cat 'it''s'",
	} {
		mode, _, _ := planExecutionFor("windows", command)
		assert.Equal(t, ExecutionShell, mode, command)
	}
	mode, argv, ok := planExecutionFor("windows", "git status --short")
	require.True(t, ok)
	assert.Equal(t, ExecutionArgv, mode)
	assert.Equal(t, Argv{Program: "git", Args: []string{"status", "--short"}}, argv)
}

func TestQuoteValueKeepsHomeExpansion(t *testing.T) {
	assert.Equal(t, "~", quoteValueFor("linux", "~"))
	assert.Equal(t, "~/Downloads", quoteValueFor("linux", "~/Downloads"))
	assert.Equal(t, "~/'My Files'", quoteValueFor("linux", "~/My Files"))
	assert.Equal(t, "'~user/x'", quoteValueFor("linux", "~user/x"))
	assert.Equal(t, "'a; rm -rf ~'", quoteValueFor("linux", "a; rm -rf ~"))
	assert.Equal(t, "'it''s'", quoteValueFor("windows", "it's"))
}
