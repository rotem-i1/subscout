// Package probe performs a light HTTP/HTTPS check against resolved hosts to
// report what is actually being served: status code, page title, Server
// header and any redirect target.
package probe

import (
	"context"
	"html"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"

	"github.com/rotem-i1/subscout/internal/ratelimit"
	"github.com/rotem-i1/subscout/internal/resolve"
)

// UserAgent identifies subscout to the hosts it probes.
const UserAgent = "subscout/1.0 (+https://github.com/rotem-i1/subscout)"

// Result is the outcome of probing a single host.
type Result struct {
	Host     string   `json:"host"`
	Addrs    []string `json:"addrs,omitempty"`
	Alive    bool     `json:"alive"`
	URL      string   `json:"url,omitempty"`
	Status   int      `json:"status,omitempty"`
	Title    string   `json:"title,omitempty"`
	Server   string   `json:"server,omitempty"`
	Redirect string   `json:"redirect,omitempty"`
}

// Prober probes hosts concurrently, bounded by a worker count and a shared
// rate limiter. It tries HTTPS first, then HTTP.
type Prober struct {
	workers int
	client  *http.Client
	rl      *ratelimit.Limiter
	schemes []string
}

// New returns a Prober with the given worker count (minimum 1).
func New(workers int, client *http.Client, rl *ratelimit.Limiter) *Prober {
	if workers < 1 {
		workers = 1
	}
	return &Prober{
		workers: workers,
		client:  client,
		rl:      rl,
		schemes: []string{"https", "http"},
	}
}

var titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

// extractTitle pulls the <title> text out of an HTML body, collapsing runs of
// whitespace and capping the length. It is rune-safe.
func extractTitle(body []byte) string {
	m := titleRe.FindSubmatch(body)
	if m == nil {
		return ""
	}
	t := html.UnescapeString(strings.Join(strings.Fields(string(m[1])), " "))
	if r := []rune(t); len(r) > 120 {
		t = string(r[:117]) + "..."
	}
	return t
}

func (p *Prober) probeOne(ctx context.Context, h resolve.Host) Result {
	res := Result{Host: h.Name, Addrs: h.Addrs}
	for _, scheme := range p.schemes {
		if err := p.rl.Wait(ctx); err != nil {
			return res
		}
		target := scheme + "://" + h.Name
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", UserAgent)

		resp, err := p.client.Do(req)
		if err != nil {
			continue // try the next scheme
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
		resp.Body.Close()

		res.Alive = true
		res.URL = target
		res.Status = resp.StatusCode
		res.Server = resp.Header.Get("Server")
		res.Title = extractTitle(body)
		if resp.Request != nil && resp.Request.URL != nil {
			if final := resp.Request.URL.String(); final != target {
				res.Redirect = final
			}
		}
		return res
	}
	return res
}

// Stream probes each host from in and emits a Result on the returned channel,
// which is closed when in is drained or ctx is cancelled.
func (p *Prober) Stream(ctx context.Context, in <-chan resolve.Host) <-chan Result {
	out := make(chan Result)
	var wg sync.WaitGroup
	wg.Add(p.workers)
	for i := 0; i < p.workers; i++ {
		go func() {
			defer wg.Done()
			for h := range in {
				select {
				case out <- p.probeOne(ctx, h):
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
