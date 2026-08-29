// Command subscout is a passive subdomain and attack-surface mapper.
//
// It discovers subdomains for a target from public sources (Certificate
// Transparency logs and public host-search APIs), keeps the ones that resolve
// in DNS, and reports what each is serving over HTTP/HTTPS.
//
// Use it only against domains you own or are explicitly authorized to test.
package main

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/rotem-i1/subscout/internal/output"
	"github.com/rotem-i1/subscout/internal/pipeline"
	"github.com/rotem-i1/subscout/internal/probe"
	"github.com/rotem-i1/subscout/internal/ratelimit"
	"github.com/rotem-i1/subscout/internal/resolve"
	"github.com/rotem-i1/subscout/internal/sources"
)

const version = "1.0.0"

func main() {
	var (
		concurrency   int
		rate          int
		dnsRate       int
		timeoutSec    int
		srcTimeoutSec int
		asJSON        bool
		asCSV         bool
		outfile       string
		noColor       bool
		silent        bool
		showVersion   bool
	)
	flag.IntVar(&concurrency, "c", 40, "concurrent workers for DNS + HTTP")
	flag.IntVar(&rate, "rate", 20, "max HTTP probes per second against the target (0 = unlimited)")
	flag.IntVar(&dnsRate, "dns-rate", 100, "max DNS lookups per second (0 = unlimited)")
	flag.IntVar(&timeoutSec, "timeout", 8, "per-probe timeout in seconds")
	flag.IntVar(&srcTimeoutSec, "source-timeout", 30, "timeout for each passive source (crt.sh can be slow)")
	flag.BoolVar(&asJSON, "json", false, "write results as JSON")
	flag.BoolVar(&asCSV, "csv", false, "write results as CSV")
	flag.StringVar(&outfile, "o", "", "write output to a file instead of stdout")
	flag.BoolVar(&noColor, "no-color", false, "disable colored table output")
	flag.BoolVar(&silent, "silent", false, "suppress the banner and progress on stderr")
	flag.BoolVar(&showVersion, "version", false, "print version and exit")
	flag.Usage = usage
	flag.Parse()

	if showVersion {
		fmt.Println("subscout", version)
		return
	}
	if asJSON && asCSV {
		fatal("choose only one of -json or -csv")
	}
	args := flag.Args()
	if len(args) != 1 {
		usage()
		os.Exit(2)
	}
	domain := normalizeDomain(args[0])
	if !validDomain(domain) {
		fatal("invalid domain: %q", args[0])
	}

	if !silent {
		fmt.Fprintf(os.Stderr, "subscout %s — passive subdomain & attack-surface mapper\n", version)
		fmt.Fprintln(os.Stderr, "!  Use only against domains you own or are explicitly authorized to test.")
		fmt.Fprintf(os.Stderr, ">  target: %s\n\n", domain)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	timeout := time.Duration(timeoutSec) * time.Second
	// Sources make a handful of requests to sometimes-slow services (crt.sh),
	// so they get their own client with a longer timeout. Probes stay snappy.
	sourceClient := newHTTPClient(time.Duration(srcTimeoutSec) * time.Second)
	probeClient := newHTTPClient(timeout)

	// DNS lookups and HTTP probes are limited separately: probes are real
	// traffic to the target's web servers, while lookups go to the local
	// resolver and are mostly served from cache.
	httpRL := ratelimit.New(rate)
	defer httpRL.Close()
	dnsRL := ratelimit.New(dnsRate)
	defer dnsRL.Close()

	opts := pipeline.Options{
		Domain:   domain,
		Sources:  sources.Default(sourceClient),
		Resolver: resolve.New(concurrency, dnsRL),
		Prober:   probe.New(concurrency, probeClient, httpRL),
	}
	if !silent {
		fmt.Fprintln(os.Stderr, ">  querying sources; resolving and probing as results arrive…")
		opts.OnSourceDone = func(name string, found int, err error) {
			if err != nil {
				fmt.Fprintf(os.Stderr, "   [%-12s] %4d  (partial: %v)\n", name, found, err)
			} else {
				fmt.Fprintf(os.Stderr, "   [%-12s] %4d\n", name, found)
			}
		}
	}

	report, err := pipeline.Run(ctx, opts)
	if report == nil {
		fatal("run failed: %v", err)
	}
	if !silent {
		fmt.Fprintln(os.Stderr) // separate the progress lines from the results
	}

	w := os.Stdout
	if outfile != "" {
		f, ferr := os.Create(outfile)
		if ferr != nil {
			fatal("create %s: %v", outfile, ferr)
		}
		defer f.Close()
		w = f
	}

	switch {
	case asJSON:
		if e := output.JSON(w, domain, report.Results); e != nil {
			fatal("write json: %v", e)
		}
	case asCSV:
		if e := output.CSV(w, report.Results); e != nil {
			fatal("write csv: %v", e)
		}
	default:
		output.Table(w, report.Results, !noColor && outfile == "" && isTerminal(os.Stdout))
	}

	if !silent {
		live := 0
		for _, r := range report.Results {
			if r.Alive {
				live++
			}
		}
		fmt.Fprintf(os.Stderr, "\n>  %d discovered · %d resolved · %d live\n",
			len(report.Candidates), len(report.Results), live)
		if ctx.Err() != nil {
			fmt.Fprintln(os.Stderr, "!  interrupted — results may be partial")
		}
	}
}

// newHTTPClient builds a client tuned for recon: short timeouts, honours proxy
// env vars, and skips TLS verification because target certificates are often
// self-signed, expired or mismatched — which is itself worth discovering.
func newHTTPClient(timeout time.Duration) *http.Client {
	tr := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   timeout,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSClientConfig:       &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS10}, //nolint:gosec // recon: report weak/invalid TLS rather than refuse it
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		ExpectContinueTimeout: time.Second,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   10,
		IdleConnTimeout:       30 * time.Second,
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout + 4*time.Second,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

// normalizeDomain strips scheme, path, credentials and port from user input.
func normalizeDomain(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndex(s, "@"); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.LastIndex(s, ":"); i >= 0 {
		s = s[:i]
	}
	return strings.Trim(strings.TrimPrefix(s, "*."), ".")
}

// validDomain does a cheap sanity check on a normalized domain.
func validDomain(d string) bool {
	if len(d) < 3 || len(d) > 253 || !strings.Contains(d, ".") {
		return false
	}
	for _, c := range d {
		switch {
		case c == '.' || c == '-':
		case c >= 'a' && c <= 'z':
		case c >= '0' && c <= '9':
		default:
			return false
		}
	}
	return true
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

func fatal(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "subscout: "+format+"\n", a...)
	os.Exit(1)
}

func usage() {
	fmt.Fprintf(os.Stderr, `subscout %s — passive subdomain & attack-surface mapper

USAGE
  subscout [flags] <domain>

EXAMPLES
  subscout example.com
  subscout -json -o assets.json example.com
  subscout -c 80 -rate 40 -timeout 5 example.com

FLAGS
`, version)
	flag.PrintDefaults()
	fmt.Fprintln(os.Stderr, "\nUse only against assets you own or are explicitly authorized to test.")
}
