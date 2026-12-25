package adapters

import (
	"encoding/json"
	"fmt"
	"io"
	"testing"

	"github.com/hwasub/neoask/internal/llm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCommandScannerReportsOnlyTheProposedCommand(t *testing.T) {
	for name, tc := range map[string]struct {
		stream string
		want   []string
	}{
		"plain":            {`{"command":"ls -la","explanation":"x"}`, []string{"ls -la"}},
		"escapes":          {`{"command":"printf \"\\n\" | grep '한글 \u0041' \\","explanation":"x"}`, []string{`printf "\n" | grep '한글 A' \`}},
		"after nested":     {`{"alternatives":[{"label":"command","command":"ls -A"}],"command":"ls"}`, []string{"ls"}},
		"nested only":      {`{"alternatives":[{"command":"ls -A"}],"explanation":"x"}`, nil},
		"key inside value": {`{"explanation":"\"command\":\"rm\"","command":"ls"}`, []string{"ls"}},
		"value named key":  {`{"explanation":"command","answer":"rm"}`, nil},
		"fenced":           {"```json\n{ \"command\" : \"ls\" }\n```", []string{"ls"}},
		"second object":    {`{"answer":"x"} {"command":"rm"}`, nil},
		"unfinished":       {`{"command":"rm -rf /tmp/a`, nil},
		"question":         {`{"clarificationQuestion":"Which one?","command":"ls"}`, nil},
		"no question":      {`{"clarificationQuestion":null,"command":"ls"}`, []string{"ls"}},
		"context request":  {`{"kind":"context_request","command":"git status"}`, nil},
		"command kind":     {`{"kind":"command","command":"ls"}`, []string{"ls"}},
		"not a string":     {`{"command":["ls"],"explanation":"x"}`, nil},
		"repeated key":     {`{"command":"ls","command":"rm"}`, []string{"ls"}},
	} {
		t.Run(name, func(t *testing.T) {
			for _, size := range []int{1, 3, len(tc.stream)} {
				var got []string
				scanner := commandScanner{notify: func(command string) { got = append(got, command) }}
				for rest := tc.stream; rest != ""; {
					n := min(size, len(rest))
					scanner.write(rest[:n])
					rest = rest[n:]
				}
				assert.Equal(t, tc.want, got, "chunks of %d bytes", size)
			}
		})
	}
}

func TestStreamReportsCommandBeforeTheResponseEnds(t *testing.T) {
	for _, toolUse := range []bool{false, true} {
		reader, writer := io.Pipe()
		commands := make(chan string)
		type outcome struct {
			output providerOutput
			err    error
		}
		finished := make(chan outcome, 1)
		go func() {
			output, err := readStreamingOutput(reader, toolUse, &llm.DebugEvent{}, func(command string) { commands <- command })
			finished <- outcome{output, err}
		}()
		send := func(part string) {
			encoded, err := json.Marshal(part)
			require.NoError(t, err)
			delta := fmt.Sprintf(`{"content":%s}`, encoded)
			if toolUse {
				delta = fmt.Sprintf(`{"tool_calls":[{"function":{"arguments":%s}}]}`, encoded)
			}
			_, err = fmt.Fprintf(writer, "data: {\"choices\":[{\"delta\":%s}]}\n\n", delta)
			require.NoError(t, err)
		}
		send(`{"command":"ls`)
		send(` -la",`)
		assert.Equal(t, "ls -la", <-commands)
		send(`"explanation":"x"}`)
		require.NoError(t, writer.Close())
		got := <-finished
		require.NoError(t, got.err)
		if toolUse {
			assert.Equal(t, map[string]any{"command": "ls -la", "explanation": "x"}, got.output.Tool)
		} else {
			assert.JSONEq(t, `{"command":"ls -la","explanation":"x"}`, got.output.Text)
		}
	}
}
