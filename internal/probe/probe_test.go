package probe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/rotem-i1/subscout/internal/ratelimit"
	"github.com/rotem-i1/subscout/internal/resolve"
)

func TestExtractTitle(t *testing.T) {
	cases := map[string]string{
		"<html><head><title>  Hello   World  </title></head>": "Hello World",
		"<TITLE>\n Multi\n Line \n</TITLE>":                   "Multi Line",
		`<title class="x">Attr Title</title>`:                 "Attr Title",
		"<title>Home &middot; GitHub &#183; x</title>":        "Home · GitHub · x",
		"<p>no title here</p>":                                "",
	}
	for body, want := range cases {
		if got := extractTitle([]byte(body)); got != want {
			t.Errorf("extractTitle(%q) = %q, want %q", body, got, want)
		}
	}
}

func TestProbeOneLiveServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Server", "test-srv/1.0")
		_, _ = w.Write([]byte("<html><title>Probed OK</title></html>"))
	}))
	defer srv.Close()

	p := New(2, srv.Client(), ratelimit.New(0))
	p.schemes = []string{"http"} // the test server is plain HTTP on a random port

	u, _ := url.Parse(srv.URL)
	res := p.probeOne(context.Background(), resolve.Host{Name: u.Host})

	if !res.Alive {
		t.Fatal("expected host to be marked alive")
	}
	if res.Status != http.StatusOK {
		t.Errorf("status = %d, want 200", res.Status)
	}
	if res.Title != "Probed OK" {
		t.Errorf("title = %q, want %q", res.Title, "Probed OK")
	}
	if res.Server != "test-srv/1.0" {
		t.Errorf("server = %q, want %q", res.Server, "test-srv/1.0")
	}
}

func TestProbeOneDeadServer(t *testing.T) {
	// Reserved TEST-NET-1 address that should never accept connections.
	p := New(1, http.DefaultClient, ratelimit.New(0))
	p.schemes = []string{"http"}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // make the attempt fail fast without real network traffic
	res := p.probeOne(ctx, resolve.Host{Name: "192.0.2.1:80"})
	if res.Alive {
		t.Fatal("expected unreachable host to be marked not alive")
	}
	if res.Host != "192.0.2.1:80" {
		t.Errorf("host = %q, want it preserved", res.Host)
	}
}

// endlessReader yields a fixed prefix and then an unbounded run of filler,
// standing in for a huge page body.
type endlessReader struct{ prefix []byte }

func (r *endlessReader) Read(p []byte) (int, error) {
	if len(r.prefix) > 0 {
		n := copy(p, r.prefix)
		r.prefix = r.prefix[n:]
		return n, nil
	}
	for i := range p {
		p[i] = 'x'
	}
	return len(p), nil
}

func TestReadHeadStopsAtClosingTitle(t *testing.T) {
	body := readHead(&endlessReader{prefix: []byte("<html><head><title>Early Title</title>")})

	if got := extractTitle(body); got != "Early Title" {
		t.Fatalf("title = %q, want %q", got, "Early Title")
	}
	// It must stop shortly after </title>, not keep pulling the whole page.
	if len(body) > 16<<10 {
		t.Fatalf("read %d bytes after </title>; expected an early stop", len(body))
	}
}

func TestReadHeadCapsBodylessStream(t *testing.T) {
	body := readHead(&endlessReader{prefix: []byte("<html>no title here")})
	if len(body) > maxBody+(8<<10) {
		t.Fatalf("read %d bytes, expected the %d cap to bound it", len(body), maxBody)
	}
	if got := extractTitle(body); got != "" {
		t.Fatalf("expected no title, got %q", got)
	}
}

func TestReadHeadFindsTitleSplitAcrossReads(t *testing.T) {
	// A reader that hands back one byte at a time forces the closing tag to
	// straddle read boundaries.
	body := readHead(iotest.OneByteReader(strings.NewReader("<title>Split</title>" + strings.Repeat("y", 100))))
	if got := extractTitle(body); got != "Split" {
		t.Fatalf("title = %q, want %q", got, "Split")
	}
}
