package cli

import (
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/version"
)

func TestRootSubcommandsRegistered(t *testing.T) {
	root := buildRoot(io.Discard, io.Discard)
	expected := []string{"ask", "model", "config", "history", "safety", "doctor", "version"}
	for _, name := range expected {
		t.Run(name, func(t *testing.T) {
			cmd, _, err := root.Find([]string{name})
			require.NoError(t, err, "subcommand %q must resolve under root", name)
			assert.Equal(t, name, firstWord(cmd.Use))
		})
	}
}

func TestConfigSubcommands(t *testing.T) {
	root := buildRoot(io.Discard, io.Discard)
	subs := []string{"show", "path", "get", "set", "reset"}
	for _, name := range subs {
		t.Run(name, func(t *testing.T) {
			cmd, _, err := root.Find([]string{"config", name})
			require.NoError(t, err)
			assert.Equal(t, name, firstWord(cmd.Use))
		})
	}
}

func TestSafetySubcommands(t *testing.T) {
	root := buildRoot(io.Discard, io.Discard)
	subs := []string{"status", "check", "path", "install", "update"}
	for _, name := range subs {
		t.Run(name, func(t *testing.T) {
			cmd, _, err := root.Find([]string{"safety", name})
			require.NoError(t, err)
			assert.Equal(t, name, firstWord(cmd.Use))
		})
	}
}

func TestHistorySubcommands(t *testing.T) {
	root := buildRoot(io.Discard, io.Discard)
	subs := []string{"list", "show", "clear"}
	for _, name := range subs {
		t.Run(name, func(t *testing.T) {
			cmd, _, err := root.Find([]string{"history", name})
			require.NoError(t, err)
			assert.Equal(t, name, firstWord(cmd.Use))
		})
	}
}

func TestAskFlagsPresent(t *testing.T) {
	root := buildRoot(io.Discard, io.Discard)
	askCmd, _, err := root.Find([]string{"ask"})
	require.NoError(t, err)

	expected := []string{"command", "answer", "stdin", "no-stdin", "dry-run", "verbose", "plain", "rich"}
	for _, name := range expected {
		t.Run(name, func(t *testing.T) {
			f := askCmd.Flags().Lookup(name)
			require.NotNil(t, f, "flag --%s must exist on ask", name)
			assert.Equal(t, "bool", f.Value.Type(), "--%s must be bool-typed", name)
		})
	}
}

func TestRootInheritsAskFlags(t *testing.T) {
	root := buildRoot(io.Discard, io.Discard)
	for _, name := range []string{"command", "answer", "dry-run", "plain", "rich"} {
		t.Run(name, func(t *testing.T) {
			f := root.Flags().Lookup(name)
			require.NotNil(t, f, "root must expose --%s for default ask flow", name)
		})
	}
}

func TestModelFlagsPresent(t *testing.T) {
	root := buildRoot(io.Discard, io.Discard)
	model, _, err := root.Find([]string{"model"})
	require.NoError(t, err)

	cases := map[string]string{
		"non-interactive": "bool",
		"provider":        "string",
		"validate":        "bool",
	}
	for name, kind := range cases {
		t.Run(name, func(t *testing.T) {
			f := model.Flags().Lookup(name)
			require.NotNil(t, f)
			assert.Equal(t, kind, f.Value.Type())
		})
	}
}

func TestHistoryFiltersFlagsPresent(t *testing.T) {
	root := buildRoot(io.Discard, io.Discard)
	history, _, err := root.Find([]string{"history"})
	require.NoError(t, err)

	for _, name := range []string{"limit", "since", "grep"} {
		t.Run(name, func(t *testing.T) {
			f := history.Flags().Lookup(name)
			require.NotNil(t, f)
		})
	}
}

func TestSafetyInstallUpdateDryRunFlag(t *testing.T) {
	root := buildRoot(io.Discard, io.Discard)
	for _, sub := range []string{"install", "update"} {
		t.Run(sub, func(t *testing.T) {
			cmd, _, err := root.Find([]string{"safety", sub})
			require.NoError(t, err)
			f := cmd.Flags().Lookup("dry-run")
			require.NotNil(t, f, "safety %s must accept --dry-run", sub)
			assert.Equal(t, "bool", f.Value.Type())
		})
	}
}

func TestDoctorOfflineFlag(t *testing.T) {
	root := buildRoot(io.Discard, io.Discard)
	doctor, _, err := root.Find([]string{"doctor"})
	require.NoError(t, err)
	f := doctor.Flags().Lookup("offline")
	require.NotNil(t, f)
	assert.Equal(t, "bool", f.Value.Type())
}

func TestRootVersionMatchesPackageVersion(t *testing.T) {
	root := buildRoot(io.Discard, io.Discard)
	assert.Equal(t, version.Version, root.Version)
}

func TestSafetyCheckRequiresArgs(t *testing.T) {
	root := buildRoot(io.Discard, io.Discard)
	cmd, _, err := root.Find([]string{"safety", "check"})
	require.NoError(t, err)
	require.NotNil(t, cmd.Args)
	assert.Error(t, cmd.Args(cmd, []string{}), "safety check must reject zero args")
}

// firstWord returns the head of a Cobra Use string ("get <key>" -> "get").
// Use field includes argument hints; tests only care about the command name.
func firstWord(use string) string {
	for i, r := range use {
		if r == ' ' {
			return use[:i]
		}
	}
	return use
}
