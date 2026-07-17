package classifier

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

type fingerprintInput struct {
	PolicyVersion string         `json:"policyVersion"`
	UserEvidence  []UserEvidence `json:"userEvidence"`
	Action        Action         `json:"action"`
}

func ActionKey(input ReviewInput) string {
	encoded, err := json.Marshal(fingerprintInput{
		PolicyVersion: PolicyVersion,
		UserEvidence:  input.UserEvidence,
		Action:        input.Action,
	})
	if err != nil {
		panic(err)
	}

	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}
