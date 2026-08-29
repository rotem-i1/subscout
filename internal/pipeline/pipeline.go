// Package pipeline wires the stages together: passive discovery -> DNS
// resolution -> HTTP probing, streaming hosts between stages over channels.
package pipeline

import (
	"context"
	"sort"
	"sync"

	"github.com/rotem-i1/subscout/internal/probe"
	"github.com/rotem-i1/subscout/internal/resolve"
	"github.com/rotem-i1/subscout/internal/sources"
)

// Options configures a run.
type Options struct {
	Domain   string
	Sources  []sources.Source
	Resolver *resolve.Resolver
	Prober   *probe.Prober

	// Optional progress callbacks (nil-safe).
	OnSourceDone func(name string, found int, err error)
	OnCandidate  func(total int)
}

// Report is the outcome of a run.
type Report struct {
	Domain     string
	Candidates []string       // every unique host discovered passively
	Results    []probe.Result // one per host that resolved
}

// Run executes the full pipeline and returns a Report. ctx cancellation stops
// the run early and yields whatever was gathered so far.
func Run(ctx context.Context, opts Options) (*Report, error) {
	// Stage 1: query every source concurrently.
	var (
		mu  sync.Mutex
		all []string
		wg  sync.WaitGroup
	)
	for _, s := range opts.Sources {
		wg.Add(1)
		go func(s sources.Source) {
			defer wg.Done()
			subs, err := s.Enumerate(ctx, opts.Domain)
			mu.Lock()
			all = append(all, subs...)
			mu.Unlock()
			if opts.OnSourceDone != nil {
				opts.OnSourceDone(s.Name(), len(subs), err)
			}
		}(s)
	}
	wg.Wait()

	candidates := sources.Merge(opts.Domain, all)
	if opts.OnCandidate != nil {
		opts.OnCandidate(len(candidates))
	}

	// Stage 2 -> 3: feed candidates through resolve into probe.
	feed := make(chan string)
	go func() {
		defer close(feed)
		for _, c := range candidates {
			select {
			case feed <- c:
			case <-ctx.Done():
				return
			}
		}
	}()

	results := opts.Prober.Stream(ctx, opts.Resolver.Stream(ctx, feed))

	var out []probe.Result
	for r := range results {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Host < out[j].Host })

	return &Report{Domain: opts.Domain, Candidates: candidates, Results: out}, ctx.Err()
}
