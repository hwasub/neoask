package classifier

import (
	"context"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

type slowClassifier struct {
	delay    time.Duration
	mu       sync.Mutex
	commands []string
}

func (s *slowClassifier) reviewed() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.commands)
}

func (s *slowClassifier) ClassifyCommand(ctx context.Context, input ReviewInput) Result {
	s.mu.Lock()
	s.commands = append(s.commands, input.Action.Command)
	s.mu.Unlock()
	result := Result{ActionKey: ActionKey(input), PolicyVersion: PolicyVersion, Verdict: VerdictAllow}
	select {
	case <-time.After(s.delay):
	case <-ctx.Done():
		result.Verdict = VerdictError
	}
	return result
}

func commandInput(command string) ReviewInput {
	input := engineInput()
	input.Action.Command = command
	return input
}

func TestPrefetcherHandsOutAPreparedReviewOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		inner := &slowClassifier{delay: 3 * time.Second}
		prefetcher := NewPrefetcher(inner)
		input := commandInput("ls")
		prefetcher.Start(t.Context(), input)
		prefetcher.Start(t.Context(), input)
		time.Sleep(2 * time.Second)

		start := time.Now()
		result := prefetcher.ClassifyCommand(t.Context(), input)
		assert.Equal(t, time.Second, time.Since(start))
		assert.True(t, result.Matches(input))
		assert.Equal(t, VerdictAllow, result.Verdict)
		assert.Equal(t, []string{"ls"}, inner.reviewed())

		prefetcher.ClassifyCommand(t.Context(), input)
		assert.Equal(t, []string{"ls", "ls"}, inner.reviewed(), "asking again must review again")
	})
}

func TestPrefetcherNeverReusesAReviewOfSomethingElse(t *testing.T) {
	evidence := commandInput("ls")
	evidence.UserEvidence = append(evidence.UserEvidence, UserEvidence{Source: EvidenceFollowUp, Content: "more"})
	directory := commandInput("ls")
	directory.Action.CWD = "/"
	for name, asked := range map[string]ReviewInput{
		"command": commandInput("rm -rf build"), "evidence": evidence, "directory": directory,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				inner := &slowClassifier{delay: time.Second}
				prefetcher := NewPrefetcher(inner)
				prefetcher.Start(t.Context(), commandInput("ls"))
				synctest.Wait()
				result := prefetcher.ClassifyCommand(t.Context(), asked)
				assert.True(t, result.Matches(asked))
				assert.Equal(t, VerdictAllow, result.Verdict)
				assert.Len(t, inner.reviewed(), 2)
			})
		})
	}
}

func TestPrefetcherCancelsReplacedAndDroppedReviews(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		inner := &slowClassifier{delay: time.Hour}
		prefetcher := NewPrefetcher(inner)
		start := time.Now()
		prefetcher.Start(t.Context(), commandInput("ls"))
		synctest.Wait()
		prefetcher.Start(t.Context(), commandInput("pwd"))
		synctest.Wait()
		prefetcher.Cancel()
		prefetcher.Cancel()
		synctest.Wait()
		assert.Zero(t, time.Since(start), "both reviews must stop without running to the end")
		assert.Equal(t, []string{"ls", "pwd"}, inner.reviewed())
	})
}

func TestPrefetcherStopsWaitingWhenTheCallerGivesUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		prefetcher := NewPrefetcher(&slowClassifier{delay: time.Hour})
		input := commandInput("ls")
		prefetcher.Start(t.Context(), input)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		assert.Equal(t, VerdictError, prefetcher.ClassifyCommand(ctx, input).Verdict)
	})
}
