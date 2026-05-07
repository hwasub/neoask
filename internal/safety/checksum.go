package safety

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// Sha256Hex returns the lowercase hex SHA-256 digest of `b`.
func Sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// VerifySha256 compares the SHA-256 digest of `b` against `expectedHex`,
// case-insensitively.
func VerifySha256(b []byte, expectedHex string) bool {
	return Sha256Hex(b) == strings.ToLower(strings.TrimSpace(expectedHex))
}
