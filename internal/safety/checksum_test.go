package safety

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSha256HexAndVerify(t *testing.T) {
	// SHA-256 of empty input is a well-known constant.
	emptyHex := "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	require.Equal(t, emptyHex, Sha256Hex(nil))
	require.Equal(t, emptyHex, Sha256Hex([]byte("")))

	require.True(t, VerifySha256(nil, emptyHex))
	require.True(t, VerifySha256(nil, strings.ToUpper(emptyHex)))
	require.False(t, VerifySha256([]byte("a"), emptyHex))

	abcHex := "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	require.Equal(t, abcHex, Sha256Hex([]byte("abc")))
	require.True(t, VerifySha256([]byte("abc"), abcHex))
	require.True(t, VerifySha256([]byte("abc"), "  "+abcHex+"  "))
}
