package sources

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
)

// RapidDNS scrapes rapiddns.io, which exposes historical subdomain records as
// an HTML table. We extract hostnames with a domain-anchored regex rather than
// parsing the whole document; Merge does the final validation and dedupe.
type RapidDNS struct{ client *http.Client }

// Name implements Source.
func (RapidDNS) Name() string { return "rapiddns" }

// Enumerate implements Source.
func (s RapidDNS) Enumerate(ctx context.Context, domain string) ([]string, error) {
	endpoint := "https://rapiddns.io/subdomain/" + url.PathEscape(domain) + "?full=1"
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
		return nil, fmt.Errorf("rapiddns: unexpected status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 15<<20))
	if err != nil {
		return nil, err
	}

	// Match one-or-more "label." groups followed by the target domain.
	re := regexp.MustCompile(`(?i)(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+` + regexp.QuoteMeta(domain))
	return re.FindAllString(string(body), -1), nil
}
