// Package pipeline wires the stages together: passive discovery -> DNS
// resolution -> HTTP probing, streaming hosts between stages over channels.
//
// Every stage runs concurrently with the others. In particular, discovery
// results are forwarded to the resolver as each source returns rather than
// after all of them have finished, so one slow source (crt.sh is routinely
// slow, and sometimes down) no longer stalls the whole run.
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

	// OnSourceDone, if set, is called as each source finishes. It may be
	// called concurrently from several goroutines.
	OnSourceDone func(name string, found int, err error)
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
	raw := fanInSources(ctx, opts)
	feed, discovered := dedupe(ctx, opts.Domain, raw)
	results := opts.Prober.Stream(ctx, opts.Resolver.Stream(ctx, feed))

	var out []probe.Result
	for r := range results {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Host < out[j].Host })

	// dedupe has finished by the time results is closed, and publishes its
	// candidate list on a buffered channel, so this never blocks.
	candidates := <-discovered
	sort.Strings(candidates)

	return &Report{Domain: opts.Domain, Candidates: candidates, Results: out}, ctx.Err()
}

// fanInSources queries every source concurrently and emits their raw fields on
// a single channel, closed once all sources have finished.
func fanInSources(ctx context.Context, opts Options) <-chan string {
	raw := make(chan string)
	go func() {
		defer close(raw)
		var wg sync.WaitGroup
		for _, s := range opts.Sources {
			wg.Add(1)
			go func(s sources.Source) {
				defer wg.Done()
				subs, err := s.Enumerate(ctx, opts.Domain)
				if opts.OnSourceDone != nil {
					opts.OnSourceDone(s.Name(), len(subs), err)
				}
				for _, sub := range subs {
					select {
					case raw <- sub:
					case <-ctx.Done():
						return
					}
				}
			}(s)
		}
		wg.Wait()
	}()
	return raw
}

// dedupe normalizes raw fields into hostnames and forwards each unique one
// exactly once. The second return value yields the complete candidate list
// after the host channel is closed.
func dedupe(ctx context.Context, domain string, raw <-chan string) (<-chan string, <-chan []string) {
	out := make(chan string)
	discovered := make(chan []string, 1)
	go func() {
		var all []string
		seen := make(map[string]struct{})
		// Registered first, so it runs last: every host is appended before
		// the list is published, and the list is published before out closes.
		defer close(out)
		defer func() { discovered <- all }()

		for r := range raw {
			for _, h := range sources.Normalize(domain, r) {
				if _, dup := seen[h]; dup {
					continue
				}
				seen[h] = struct{}{}
				all = append(all, h)
				select {
				case out <- h:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out, discovered
}
