package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// CrtSh queries crt.sh, a public search over Certificate Transparency logs.
// CT logs record every TLS certificate issued for a domain, which makes them
// one of the richest passive sources of subdomains.
type CrtSh struct{ client *http.Client }

// Name implements Source.
func (CrtSh) Name() string { return "crt.sh" }

// Enumerate implements Source.
func (s CrtSh) Enumerate(ctx context.Context, domain string) ([]string, error) {
	endpoint := "https://crt.sh/?output=json&q=" + url.QueryEscape("%."+domain)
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
		return nil, fmt.Errorf("crt.sh: unexpected status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 30<<20))
	if err != nil {
		return nil, err
	}

	var entries []struct {
		NameValue  string `json:"name_value"`
		CommonName string `json:"common_name"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, fmt.Errorf("crt.sh: parse response: %w", err)
	}

	out := make([]string, 0, len(entries)*2)
	for _, e := range entries {
		out = append(out, e.NameValue, e.CommonName)
	}
	return out, nil
}
