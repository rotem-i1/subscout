package sources

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// HackerTarget queries the free hostsearch API, which returns "host,ip" lines
// gathered from public DNS datasets. The free tier is rate limited; when the
// quota is exhausted it returns an error string instead of data, which we
// surface as a partial-result error.
type HackerTarget struct{ client *http.Client }

// Name implements Source.
func (HackerTarget) Name() string { return "hackertarget" }

// Enumerate implements Source.
func (s HackerTarget) Enumerate(ctx context.Context, domain string) ([]string, error) {
	endpoint := "https://api.hackertarget.com/hostsearch/?q=" + url.QueryEscape(domain)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("hackertarget: unexpected status %d", resp.StatusCode)
	}

	var out []string
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		// Quota / error responses are plain sentences, not "host,ip" rows.
		if strings.Contains(line, "API count exceeded") || strings.HasPrefix(line, "error") {
			return out, fmt.Errorf("hackertarget: %s", line)
		}
		host, _, _ := strings.Cut(line, ",")
		out = append(out, host)
	}
	return out, sc.Err()
}
