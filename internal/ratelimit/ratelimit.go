// Package ratelimit implements a small token-bucket limiter used to keep
// subscout's network footprint polite. It is intentionally dependency-free so
// the whole tool builds with only the Go standard library.
package ratelimit

import (
	"context"
	"time"
)

// Limiter allows up to a fixed number of operations per second, with a burst
// equal to that rate. The zero behaviour (rate <= 0) is "no limit". A Limiter
// is safe for concurrent use by multiple goroutines.
type Limiter struct {
	tokens chan struct{}
	stop   chan struct{}
}

// New returns a Limiter permitting ratePerSec operations per second. A value
// <= 0 disables limiting entirely (Wait then returns immediately).
func New(ratePerSec int) *Limiter {
	if ratePerSec <= 0 {
		return &Limiter{} // nil channels: Wait never blocks, Close is a no-op.
	}
	l := &Limiter{
		tokens: make(chan struct{}, ratePerSec),
		stop:   make(chan struct{}),
	}
	for i := 0; i < ratePerSec; i++ {
		l.tokens <- struct{}{}
	}
	interval := time.Second / time.Duration(ratePerSec)
	go l.refill(interval)
	return l
}

func (l *Limiter) refill(interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			select {
			case l.tokens <- struct{}{}:
			default: // bucket full — drop the token
			}
		case <-l.stop:
			return
		}
	}
}

// Wait blocks until a token is available or ctx is cancelled, in which case it
// returns ctx.Err().
func (l *Limiter) Wait(ctx context.Context) error {
	if l == nil || l.tokens == nil {
		return ctx.Err()
	}
	select {
	case <-l.tokens:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close stops the background refill goroutine. It is safe to call once.
func (l *Limiter) Close() {
	if l == nil || l.stop == nil {
		return
	}
	close(l.stop)
}
