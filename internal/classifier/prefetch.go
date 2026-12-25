package classifier

import (
	"context"
	"sync"
)

// Prefetcher lets a review start while the proposal is still arriving. A
// prepared result is handed out at most once, and only for the exact action
// and evidence it was made for, so it can never stand in for another command.
type Prefetcher struct {
	inner   CommandClassifier
	mu      sync.Mutex
	pending *pendingReview
}

type pendingReview struct {
	key    string
	cancel context.CancelFunc
	done   chan struct{}
	result Result
}

func NewPrefetcher(inner CommandClassifier) *Prefetcher {
	return &Prefetcher{inner: inner}
}

// Start reviews input in the background and replaces any other pending review.
func (p *Prefetcher) Start(ctx context.Context, input ReviewInput) {
	key := ActionKey(input)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pending != nil {
		if p.pending.key == key {
			return
		}
		p.pending.cancel()
	}
	ctx, cancel := context.WithCancel(ctx)
	review := &pendingReview{key: key, cancel: cancel, done: make(chan struct{})}
	p.pending = review
	go func() {
		defer close(review.done)
		review.result = p.inner.ClassifyCommand(ctx, input)
	}()
}

// Cancel drops the pending review.
func (p *Prefetcher) Cancel() {
	if review := p.take(); review != nil {
		review.cancel()
	}
}

func (p *Prefetcher) ClassifyCommand(ctx context.Context, input ReviewInput) Result {
	review := p.take()
	if review == nil {
		return p.inner.ClassifyCommand(ctx, input)
	}
	defer review.cancel()
	if review.key == ActionKey(input) {
		select {
		case <-review.done:
			return review.result
		case <-ctx.Done():
		}
	}
	return p.inner.ClassifyCommand(ctx, input)
}

func (p *Prefetcher) take() *pendingReview {
	p.mu.Lock()
	defer p.mu.Unlock()
	review := p.pending
	p.pending = nil
	return review
}
