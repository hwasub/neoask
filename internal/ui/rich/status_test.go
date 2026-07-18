package rich

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWithStatusRunsRunner(t *testing.T) {
	var out bytes.Buffer
	got, err := WithStatus(context.Background(), "Asking model", &out, func(context.Context) (int, error) {
		return 42, nil
	})
	require.NoError(t, err)
	assert.Equal(t, 42, got)
	assert.Contains(t, out.String(), "Asking model")
	assert.Contains(t, out.String(), "⠋", "rich spinner uses braille frames")
	assert.NotContains(t, out.String(), "neoask")
}
