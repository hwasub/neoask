package ask

import (
	"crypto/rand"
	"io"
	"math/big"
	"strconv"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/safety"
)

type ConfirmationMethod string

const (
	ConfirmationTyped   ConfirmationMethod = "numeric_challenge_typed"
	ConfirmationClicked ConfirmationMethod = "numeric_challenge_clicked"
)

type ConfirmationChallenge struct {
	Expected string
	Choices  []string
}

type ConfirmationResult struct {
	Confirmed bool
	Method    ConfirmationMethod
}

func RequiresHighRiskConfirmation(result *classifier.Result) bool {
	if result == nil {
		return false
	}
	if result.Verdict == classifier.VerdictBlock {
		return true
	}
	if result.LLM != nil && (result.LLM.RiskLevel == classifier.RiskHigh || result.LLM.RiskLevel == classifier.RiskCritical) {
		return true
	}
	for _, finding := range result.Native.Findings {
		if finding.Severity == safety.SeverityHigh || finding.Severity == safety.SeverityCritical {
			return true
		}
	}
	return false
}

func NewNumericConfirmationChallenge(reader io.Reader) (ConfirmationChallenge, error) {
	if reader == nil {
		reader = rand.Reader
	}
	choices := make([]string, 0, 3)
	seen := map[int]struct{}{}
	for len(choices) < 3 {
		value, err := rand.Int(reader, big.NewInt(90))
		if err != nil {
			return ConfirmationChallenge{}, err
		}
		number := int(value.Int64()) + 10
		if _, exists := seen[number]; exists {
			continue
		}
		seen[number] = struct{}{}
		choices = append(choices, strconv.Itoa(number))
	}
	index, err := rand.Int(reader, big.NewInt(3))
	if err != nil {
		return ConfirmationChallenge{}, err
	}
	return ConfirmationChallenge{Expected: choices[index.Int64()], Choices: choices}, nil
}
