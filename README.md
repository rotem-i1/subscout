# subscout

**Passive subdomain & attack-surface mapper — written in Go, zero dependencies.**

[![CI](https://github.com/rotem-i1/subscout/actions/workflows/ci.yml/badge.svg)](https://github.com/rotem-i1/subscout/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/rotem-i1/subscout.svg)](https://pkg.go.dev/github.com/rotem-i1/subscout)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
![Go 1.27](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go)

`subscout` maps an organization's public web footprint. Give it a domain you are
authorized to test and it will:

1. **Discover** subdomains from public sources — Certificate Transparency logs
   and public host-search datasets. No brute-forcing, no wordlists, nothing
   aimed at the target's own infrastructure.
2. **Resolve** each candidate against DNS and keep only the ones that exist.
3. **Probe** the survivors over HTTP/HTTPS to report what they serve: status
   code, page title, `Server` header and any redirect.
4. **Report** as a colored table, JSON, or CSV — ready to pipe into your next tool.

It leans on the same idea the pros use: **certificates and public DNS leak an
org's attack surface**, and you can map most of it without ever touching the
target aggressively.

---

## Demo

Real output against `github.com` (abridged — 108 live hosts in full). Note the
first line: crt.sh was mid-outage during this run, so subscout carried on with
the other sources instead of failing.

```console
$ subscout github.com
subscout 1.0.0 — passive subdomain & attack-surface mapper
!  Use only against domains you own or are explicitly authorized to test.
>  target: github.com

   [hackertarget]   51
   [rapiddns    ]  174
   [crt.sh      ]    0  (partial: crt.sh: unexpected status 502)

>  115 unique candidates — resolving and probing…

CODE    HOST                             SERVER            TITLE / REDIRECT
200     admin.github.com                 nginx             -> https://github.okta.com/app/githubincprod_stafftoolsok…  GitHub, Inc. - Prod - Sign In
200     api.github.com                   github.com
401     central.github.com               nginx/1.31.4
200     cli.github.com                   GitHub.com        GitHub CLI | Take GitHub to the command line
200     codeql.github.com                GitHub.com        CodeQL
200     docs.github.com                                    -> https://docs.github.com/en  GitHub Docs
503     atom-installer.github.com        Varnish           503 No healthy IP available for the backend
403     f.cloud.github.com               GitHub Cloud
DNS     autodiscover.github.com                            2603:1046:c12:1400::8, 40.99.44.24, 40.99.44.8, …
200     bounty.github.com                GitHub.com        GitHub Security | GitHub Bug Bounty
200     securitylab.github.com           GitHub.com        GitHub Security Lab | Securing open source software, together.
200     support.enterprise.github.com    nginx             -> https://github.okta.com/app/zendesk/kxpia17hETAUWOCDZB…  GitHub, Inc. - Prod - Sign In
404     gandalf.github.com               GitHub.com        Page not found · GitHub Pages
...

>  115 discovered · 113 resolved · 108 live
```

Two seconds of passive recon surfaces the Okta SSO endpoints, an auth-gated
internal service (`central`, 401), a dead backend (`atom-installer`, 503) and
mail-only infrastructure (`autodiscover`, DNS but no web) — the kind of map you
want before a real engagement.

Discovery runs on stderr so it never pollutes the machine-readable output on
stdout — `subscout target.com -json | jq` just works.

---

## Install

**With Go (recommended):**

```sh
go install github.com/rotem-i1/subscout/cmd/subscout@latest
```

The binary lands in `$(go env GOPATH)/bin` (usually `~/go/bin`) — add it to
your `PATH` if it isn't already.

**On Kali / Debian / Ubuntu** (if you don't have Go yet):

```sh
sudo apt install -y golang-go
go install github.com/rotem-i1/subscout/cmd/subscout@latest
```

**From source:**

```sh
git clone https://github.com/rotem-i1/subscout
cd subscout
make build        # produces ./bin/subscout
```

The only build requirement is the Go toolchain (**1.21+**). **subscout has no
third-party dependencies** — nothing to audit, nothing to pin. It is pure Go and
cross-compiles to a single static binary for Linux, macOS and Windows
(`GOOS=linux GOARCH=amd64 go build ./cmd/subscout`).

---

## Usage

```
subscout [flags] <domain>
```

| Flag | Default | Description |
|------|---------|-------------|
| `-c` | `40` | Concurrent workers for DNS + HTTP |
| `-rate` | `20` | Max network requests per second (`0` = unlimited) |
| `-timeout` | `8` | Per-probe timeout, seconds |
| `-source-timeout` | `30` | Per-source timeout, seconds (crt.sh can be slow) |
| `-json` | | Write results as JSON |
| `-csv` | | Write results as CSV |
| `-o <file>` | | Write output to a file instead of stdout |
| `-no-color` | | Disable colored table output |
| `-silent` | | Suppress the banner and progress on stderr |
| `-version` | | Print version and exit |

**Examples:**

```sh
subscout example.com                          # colored table
subscout -json -o assets.json example.com     # JSON to a file
subscout -csv example.com > assets.csv        # CSV to stdout
subscout -c 80 -rate 40 -timeout 5 example.com # go faster on a big target
subscout -silent -json example.com | jq '.results[] | select(.status==200)'
```

Colors auto-disable when stdout is not a terminal, so piping stays clean.

---

## How it works

```mermaid
flowchart LR
    A[domain] --> S{{passive sources}}
    S --> C1[crt.sh]
    S --> C2[hackertarget]
    S --> C3[rapiddns]
    C1 & C2 & C3 --> M[merge · normalize · dedupe]
    M --> R[[DNS resolve pool]]
    R --> P[[HTTP probe pool]]
    P --> O[table / json / csv]
```

The three stages are wired as a streaming pipeline over Go channels: as soon as
a candidate resolves it is handed to a probe worker, so DNS and HTTP work
overlap instead of running in lockstep. Both pools are bounded by `-c` and share
a single token-bucket rate limiter, so the tool's total network footprint stays
predictable no matter how many hosts turn up.

### Sources

| Source | Data | Key required |
|--------|------|:---:|
| **crt.sh** | Certificate Transparency logs | no |
| **hackertarget** | Public host-search API (`host,ip`) | no |
| **rapiddns** | Historical subdomain records | no |

Adding a source is a ~30-line file implementing one interface:

```go
type Source interface {
    Name() string
    Enumerate(ctx context.Context, domain string) ([]string, error)
}
```

A failing source degrades gracefully — it returns whatever it gathered plus an
error, which is reported as `(partial: …)` while the rest of the run continues.

---

## Responsible use

subscout is a reconnaissance tool for **authorized** security work — your own
assets, a client engagement with a signed scope, or a bug-bounty program whose
rules permit it. Discovery is entirely passive (it queries public logs and
APIs), but the resolve and probe stages do send traffic to the target, so:

- Only run it against domains you own or have **explicit written authorization**
  to test.
- Keep `-rate` sane. The default is deliberately gentle.
- Unauthorized scanning may be illegal in your jurisdiction. **You are
  responsible for how you use this tool.**

---

## Design notes

- **Zero third-party dependencies** — standard library only. Trivial to build,
  install, and audit.
- **Idiomatic concurrency** — `context`-based cancellation (clean `Ctrl-C`),
  channel pipeline, bounded worker pools, a hand-rolled token-bucket limiter.
- **Tested** — unit tests cover host normalization, the rate limiter's
  throttle/cancel behavior, DNS filtering, and HTTP probing (via `httptest`).
  CI runs `go vet`, `gofmt`, and `go test -race` on every push.
- **`internal/` layout** — the packages (`sources`, `resolve`, `probe`,
  `pipeline`, `output`, `ratelimit`) each do one job and are wired together in
  `cmd/subscout`.

---

## Roadmap

- [ ] Optional key-based sources (VirusTotal, SecurityTrails, Shodan)
- [ ] Optional active DNS brute-force with a wordlist (opt-in, off by default)
- [ ] Wildcard-DNS detection and filtering
- [ ] Security-header / TLS grading on probed hosts
- [ ] `-resume` from a previous JSON run

---

## License

MIT — see [LICENSE](LICENSE).
