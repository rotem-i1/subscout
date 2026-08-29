// Package resolve turns a stream of candidate hostnames into the subset that
// actually resolves in DNS, using a bounded worker pool.
package resolve

import (
	"context"
	"net"
	"sync"

	"github.com/rotem-i1/subscout/internal/ratelimit"
)

// Host is a hostname that resolved, together with its addresses.
type Host struct {
	Name  string
	Addrs []string
}

// Resolver resolves hostnames concurrently, bounded by a worker count and a
// shared rate limiter.
type Resolver struct {
	workers int
	rl      *ratelimit.Limiter
	res     *net.Resolver
}

// New returns a Resolver with the given worker count (minimum 1).
func New(workers int, rl *ratelimit.Limiter) *Resolver {
	if workers < 1 {
		workers = 1
	}
	return &Resolver{workers: workers, rl: rl, res: net.DefaultResolver}
}

// Stream reads candidate names from in and emits the ones that resolve on the
// returned channel, which is closed when in is drained or ctx is cancelled.
func (r *Resolver) Stream(ctx context.Context, in <-chan string) <-chan Host {
	out := make(chan Host)
	var wg sync.WaitGroup
	wg.Add(r.workers)
	for i := 0; i < r.workers; i++ {
		go func() {
			defer wg.Done()
			for name := range in {
				if err := r.rl.Wait(ctx); err != nil {
					return
				}
				addrs, err := r.res.LookupHost(ctx, name)
				if err != nil || len(addrs) == 0 {
					continue
				}
				select {
				case out <- Host{Name: name, Addrs: addrs}:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	go func() {
		wg.Wait()
		close(out)
	}()
	return out
}
