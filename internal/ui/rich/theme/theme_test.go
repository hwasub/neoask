package theme

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// A block verdict (dangerous) and an error verdict (review unavailable) must
// not share a color; the glyphs ■ / ◆ are the other distinguishing channel.
func TestBlockAndErrorAreVisuallyDistinct(t *testing.T) {
	assert.NotEqual(t, Block, Error)
	assert.Equal(t, Block, VerdictColor("block"))
	assert.Equal(t, Block, VerdictColor("deny"))
	assert.Equal(t, Error, VerdictColor("error"))
}

func TestVerdictColorFallsBackToMuted(t *testing.T) {
	assert.Equal(t, Muted, VerdictColor("mystery"))
}
