package resolve

import (
	"context"
	"testing"

	"github.com/rotem-i1/subscout/internal/ratelimit"
)

func TestStreamKeepsResolvable(t *testing.T) {
	r := New(2, ratelimit.New(0))
	in := make(chan string, 2)
	in <- "localhost"              // resolves everywhere
	in <- "does-not-exist.invalid" // .invalid never resolves (RFC 2606)
	close(in)

	var got []Host
	for h := range r.Stream(context.Background(), in) {
		got = append(got, h)
	}
	if len(got) != 1 {
		t.Fatalf("expected exactly 1 resolvable host, got %d: %+v", len(got), got)
	}
	if got[0].Name != "localhost" || len(got[0].Addrs) == 0 {
		t.Fatalf("expected localhost with addresses, got %+v", got[0])
	}
}
