package cli

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/i18n"
)

func TestCommandLineErrorsAreLocalized(t *testing.T) {
	require.NoError(t, i18n.Load("ko"))
	t.Cleanup(func() { require.NoError(t, i18n.Load("en")) })
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"--nope"}, []string{"알 수 없는 옵션", "--nope", "neoask --help"}},
		{[]string{"config", "-z"}, []string{"알 수 없는 옵션", "-z", "neoask config --help"}},
		{[]string{"model", "--provider"}, []string{"--provider", "값이 필요"}},
		{[]string{"history", "--limit", "x"}, []string{"--limit", `"x"`}},
		{[]string{"config", "get"}, []string{"인자 1개", "0개", "neoask config get <key>"}},
		{[]string{"safety", "check"}, []string{"하나 이상", "neoask safety check"}},
	} {
		var out bytes.Buffer
		root := buildRoot(&out, &out)
		root.SetArgs(tc.args)
		err := root.Execute()
		require.Error(t, err, tc.args)
		for _, want := range tc.want {
			assert.Contains(t, err.Error(), want, tc.args)
		}
	}
}
