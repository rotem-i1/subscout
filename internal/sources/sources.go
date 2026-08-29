// Package sources provides passive, keyless subdomain discovery.
//
// Every Source queries a public dataset (Certificate Transparency logs,
// public DNS/host search APIs) — it never brute-forces the target or touches
// the target's own infrastructure. Sources are safe for concurrent use and
// return partial results plus an error rather than failing the whole run.
package sources

import (
	"context"
	"net/http"
	"sort"
	"strings"
)

const userAgent = "subscout/1.0 (+https://github.com/rotem-i1/subscout)"

// Source is a passive source of subdomains for a given apex domain.
type Source interface {
	// Name is a short identifier used in progress output.
	Name() string
	// Enumerate returns subdomains discovered for domain. Implementations
	// should honor ctx cancellation and return whatever they gathered so far
	// alongside any error.
	Enumerate(ctx context.Context, domain string) ([]string, error)
}

// Default returns the built-in sources that need no API key.
func Default(client *http.Client) []Source {
	return []Source{
		CrtSh{client: client},
		HackerTarget{client: client},
		RapidDNS{client: client},
	}
}

// clean normalizes a raw host candidate and reports whether it is a valid
// subdomain of domain (or the apex itself). It lowercases, strips wildcards,
// URL cruft and ports, then verifies the ".domain" suffix.
func clean(raw, domain string) (string, bool) {
	h := strings.ToLower(strings.TrimSpace(raw))
	h = strings.TrimPrefix(h, "*.")
	h = strings.TrimPrefix(h, ".")
	if i := strings.Index(h, "://"); i >= 0 {
		h = h[i+3:]
	}
	if i := strings.IndexAny(h, "/?#"); i >= 0 {
		h = h[:i]
	}
	if i := strings.LastIndex(h, "@"); i >= 0 {
		h = h[i+1:]
	}
	if i := strings.LastIndex(h, ":"); i >= 0 {
		h = h[:i]
	}
	h = strings.Trim(h, ".")
	if h == "" || strings.ContainsAny(h, " \t*_") {
		return "", false
	}
	if h == domain {
		return h, true
	}
	if strings.HasSuffix(h, "."+domain) {
		return h, true
	}
	return "", false
}

// isSep reports whether r separates hosts within a single raw field. A source
// may pack several hosts into one string (crt.sh does this with newlines).
func isSep(r rune) bool {
	return r == '\n' || r == '\r' || r == ',' || r == ' ' || r == '\t'
}

// Normalize splits one raw field from a source into the valid, normalized
// hostnames it contains. It does not dedupe — callers that stream results hold
// their own seen-set; Merge does it for the batch case.
func Normalize(domain, raw string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(raw, isSep) {
		if h, ok := clean(part, domain); ok {
			out = append(out, h)
		}
	}
	return out
}

// Merge normalizes, filters to domain, dedupes and sorts candidate hosts.
func Merge(domain string, candidates []string) []string {
	set := make(map[string]struct{})
	for _, c := range candidates {
		for _, h := range Normalize(domain, c) {
			set[h] = struct{}{}
		}
	}
	out := make([]string, 0, len(set))
	for h := range set {
		out = append(out, h)
	}
	sort.Strings(out)
	return out
}
