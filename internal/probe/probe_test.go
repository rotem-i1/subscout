package probe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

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
