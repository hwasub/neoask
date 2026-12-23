package executor

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCmdReceivesCommandUnchanged(t *testing.T) {
	for command, want := range map[string]string{
		`echo "a b"&echo c`:          "\"a b\"\nc",
		`echo one|findstr "one two"`: "one",
		`exit /b 3`:                  "",
	} {
		result, err := ExecuteCommand(t.Context(), shellCommand(command), Options{
			Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}, Shell: "cmd.exe",
		})
		require.NoError(t, err, command)
		assert.Equal(t, want, strings.TrimSpace(result.StdoutPreview), command)
		require.NotNil(t, result.ExitCode, command)
		if strings.HasPrefix(command, "exit") {
			assert.Equal(t, 3, *result.ExitCode)
		}
	}
}
