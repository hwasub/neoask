package safety

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeCommandForFallback(t *testing.T) {
	cases := []struct {
		id   string
		in   string
		want string
	}{
		{"N1", "# x\n  ls  ", "ls"},
		{"N2", "ls\\\n -la", "ls -la"},
		{"N3", "a   b\nc", "a b c"},
		{"empty", "", ""},
		{"whitespace_only", "   \n  ", ""},
		{"comment_only", "# comment", ""},
		{"multiline_with_comment_and_real",
			"# x\nrm -rf /",
			"rm -rf /",
		},
		{"line_continuation_rm",
			"rm \\\n -rf /",
			"rm -rf /",
		},
	}

	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			require.Equal(t, c.want, NormalizeCommandForFallback(c.in))
		})
	}
}
