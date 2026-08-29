package ratelimit

import (
	"context"
	"testing"
	"time"
)

func TestNoLimitNeverBlocks(t *testing.T) {
	l := New(0)
	defer l.Close()
	for i := 0; i < 100; i++ {
		if err := l.Wait(context.Background()); err != nil {
			t.Fatalf("Wait returned error with no limit: %v", err)
		}
	}
}

func TestWaitHonoursCancellation(t *testing.T) {
	l := New(1) // burst of 1
	defer l.Close()
	if err := l.Wait(context.Background()); err != nil {
		t.Fatalf("first Wait should succeed: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := l.Wait(ctx); err == nil {
		t.Fatal("Wait should return the cancellation error once the burst is spent")
	}
}

func TestLimitThrottles(t *testing.T) {
	l := New(20) // burst 20, then ~1 token / 50ms
	defer l.Close()
	ctx := context.Background()
	for i := 0; i < 20; i++ { // drain the burst
		_ = l.Wait(ctx)
	}
	start := time.Now()
	if err := l.Wait(ctx); err != nil { // must wait for a refill tick
		t.Fatalf("Wait: %v", err)
	}
	if elapsed := time.Since(start); elapsed < 10*time.Millisecond {
		t.Fatalf("expected throttling after burst, waited only %v", elapsed)
	}
}
