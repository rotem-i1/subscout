package pipeline

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/rotem-i1/subscout/internal/probe"
	"github.com/rotem-i1/subscout/internal/ratelimit"
	"github.com/rotem-i1/subscout/internal/resolve"
)

// stubSource returns a fixed set of hosts after an optional delay, so tests can
// model a slow source without touching the network.
// testDomain is a reserved-style name that never resolves for real.
const testDomain = "subscout-test.invalid"

type stubSource struct {
	name  string
	hosts []string
	delay time.Duration
	err   error
}

func (s stubSource) Name() string { return s.name }

func (s stubSource) Enumerate(ctx context.Context, _ string) ([]string, error) {
	select {
	case <-time.After(s.delay):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return s.hosts, s.err
}

// newTestOptions wires a fully hermetic pipeline: a fake resolver that accepts
// any host under testDomain, and an HTTP client that dials a local test server
// no matter which hostname is requested. No DNS or external traffic occurs.
func newTestOptions(t *testing.T, srcs []stubSource, workers int, serverDelay time.Duration) (Options, func()) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(serverDelay)
		_, _ = w.Write([]byte("<title>stub</title>"))
	}))
	u, err := url.Parse(srv.URL)
	if err != nil {
		srv.Close()
		t.Fatalf("parse test server url: %v", err)
	}
	addr := u.Host

	tr := srv.Client().Transport.(*http.Transport).Clone()
	tr.TLSClientConfig.InsecureSkipVerify = true // cert is for 127.0.0.1, not our fake names
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	client := &http.Client{Transport: tr, Timeout: 5 * time.Second}

	lookup := func(_ context.Context, host string) ([]string, error) {
		if strings.HasSuffix(host, "."+testDomain) {
			return []string{"127.0.0.1"}, nil
		}
		return nil, errors.New("no such host")
	}

	opts := Options{
		Domain:   testDomain,
		Resolver: resolve.NewWithLookup(workers, ratelimit.New(0), lookup),
		Prober:   probe.New(workers, client, ratelimit.New(0)),
	}
	for _, s := range srcs {
		opts.Sources = append(opts.Sources, s)
	}
	return opts, srv.Close
}

func TestRunDedupesAcrossSources(t *testing.T) {
	opts, done := newTestOptions(t, []stubSource{
		{name: "srcA", hosts: []string{"one." + testDomain, "two." + testDomain}},
		{name: "srcB", hosts: []string{"two." + testDomain, "three." + testDomain}}, // "two" overlaps
	}, 4, 0)
	defer done()

	rep, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(rep.Candidates) != 3 {
		t.Fatalf("expected 3 unique candidates, got %d: %v", len(rep.Candidates), rep.Candidates)
	}
	for i := 1; i < len(rep.Candidates); i++ {
		if rep.Candidates[i-1] >= rep.Candidates[i] {
			t.Fatalf("candidates not sorted/unique: %v", rep.Candidates)
		}
	}
}

// TestRunDoesNotStallOnSlowSource is the regression test for the streaming
// pipeline. With a single worker and a deliberately slow server, probing the
// fast source's hosts takes about as long as the slow source's delay. If the
// pipeline waited for every source before probing (the old behaviour) the two
// costs would add up; because they overlap, the run finishes in roughly the
// larger of the two.
func TestRunDoesNotStallOnSlowSource(t *testing.T) {
	const (
		sourceDelay = 600 * time.Millisecond
		probeDelay  = 200 * time.Millisecond
	)
	opts, done := newTestOptions(t, []stubSource{
		{name: "fast", hosts: []string{"a." + testDomain, "b." + testDomain, "c." + testDomain}},
		{name: "slow", hosts: []string{"d." + testDomain}, delay: sourceDelay},
	}, 1, probeDelay)
	defer done()

	start := time.Now()
	rep, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	elapsed := time.Since(start)

	if len(rep.Results) != 4 {
		t.Fatalf("expected 4 resolved hosts, got %d", len(rep.Results))
	}
	// Streaming: ~sourceDelay + one probe. Serialized: sourceDelay + 4 probes.
	limit := sourceDelay + 3*probeDelay
	if elapsed > limit {
		t.Fatalf("run took %v (limit %v) — sources and probing are not overlapping", elapsed, limit)
	}
}

func TestRunSurvivesFailingSource(t *testing.T) {
	opts, done := newTestOptions(t, []stubSource{
		{name: "broken", err: errors.New("boom")},
		{name: "working", hosts: []string{"ok." + testDomain}},
	}, 4, 0)
	defer done()

	var reported []string
	opts.OnSourceDone = func(name string, _ int, err error) {
		if err != nil {
			reported = append(reported, name)
		}
	}

	rep, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(rep.Results) != 1 {
		t.Fatalf("a failing source must not lose the working one; got %d results", len(rep.Results))
	}
	if len(reported) != 1 || reported[0] != "broken" {
		t.Fatalf("expected the failing source to be reported, got %v", reported)
	}
}

func TestRunHonoursCancellation(t *testing.T) {
	opts, done := newTestOptions(t, []stubSource{
		{name: "slow", hosts: []string{"x." + testDomain}, delay: 5 * time.Second},
	}, 4, 0)
	defer done()

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	start := time.Now()
	rep, err := Run(ctx, opts)
	if err == nil {
		t.Fatal("expected a context error from a cancelled run")
	}
	if rep == nil {
		t.Fatal("Run must still return a report on cancellation")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("cancellation took %v — ctx is not propagating", elapsed)
	}
}
