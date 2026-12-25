package theme

import (
	"image/color"
	"math"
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

// The palette is fixed instead of being chosen from the terminal background,
// so each color has to be readable on white and on black.
func TestPaletteIsReadableOnLightAndDarkBackgrounds(t *testing.T) {
	for name, c := range map[string]color.Color{
		"Muted": Muted, "Accent": Accent, "Allow": Allow, "Warn": Warn, "Block": Block, "Error": Error,
	} {
		assert.GreaterOrEqual(t, contrast(c, color.White), 3.9, "%s on white", name)
		assert.GreaterOrEqual(t, contrast(c, color.Black), 3.9, "%s on black", name)
	}
}

func contrast(a, b color.Color) float64 {
	high, low := luminance(a), luminance(b)
	if high < low {
		high, low = low, high
	}
	return (high + 0.05) / (low + 0.05)
}

func luminance(c color.Color) float64 {
	linear := func(v uint32) float64 {
		s := float64(v) / 0xffff
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	r, g, b, _ := c.RGBA()
	return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
}
