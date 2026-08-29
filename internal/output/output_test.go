package output

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rotem-i1/subscout/internal/probe"
)

func sample() []probe.Result {
	return []probe.Result{
		{Host: "a.example.com", Alive: true, Status: 200, URL: "https://a.example.com",
			Title: "Hello", Server: "nginx", Addrs: []string{"1.2.3.4", "5.6.7.8"}},
		{Host: "b.example.com", Alive: false, Addrs: []string{"9.9.9.9"}},
		{Host: "c.example.com", Alive: true, Status: 301, URL: "https://c.example.com",
			Redirect: "https://elsewhere.example.com/", Server: "cloudflare"},
	}
}

func TestJSONRoundTrips(t *testing.T) {
	var buf bytes.Buffer
	if err := JSON(&buf, "example.com", sample()); err != nil {
		t.Fatalf("JSON: %v", err)
	}
	var got struct {
		Domain  string         `json:"domain"`
		Count   int            `json:"count"`
		Results []probe.Result `json:"results"`
	}
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, buf.String())
	}
	if got.Domain != "example.com" || got.Count != 3 || len(got.Results) != 3 {
		t.Fatalf("unexpected document: %+v", got)
	}
	if got.Results[0].Title != "Hello" || got.Results[1].Alive {
		t.Fatalf("fields did not survive the round trip: %+v", got.Results)
	}
}

func TestCSVHasHeaderAndOneRowPerResult(t *testing.T) {
	var buf bytes.Buffer
	if err := CSV(&buf, sample()); err != nil {
		t.Fatalf("CSV: %v", err)
	}
	rows, err := csv.NewReader(&buf).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(rows) != 4 { // header + 3 results
		t.Fatalf("expected 4 rows, got %d: %v", len(rows), rows)
	}
	if rows[0][0] != "host" || rows[0][1] != "alive" {
		t.Fatalf("unexpected header: %v", rows[0])
	}
	if rows[1][2] != "200" || rows[2][2] != "" { // dead host has no status
		t.Fatalf("status column wrong: %v / %v", rows[1], rows[2])
	}
	if rows[1][7] != "1.2.3.4 5.6.7.8" {
		t.Fatalf("addrs column wrong: %q", rows[1][7])
	}
}

func TestTablePlainAndColored(t *testing.T) {
	var plain bytes.Buffer
	Table(&plain, sample(), false)
	out := plain.String()
	for _, want := range []string{"CODE", "HOST", "a.example.com", "200", "DNS", "Hello", "-> https://elsewhere.example.com/"} {
		if !strings.Contains(out, want) {
			t.Errorf("plain table missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\033[") {
		t.Error("plain table must not contain ANSI escapes")
	}

	var colored bytes.Buffer
	Table(&colored, sample(), true)
	if !strings.Contains(colored.String(), cGreen) {
		t.Error("colored table should color a 2xx row green")
	}
}

func TestTruncateIsRuneSafe(t *testing.T) {
	if got := truncate("hello", 10); got != "hello" {
		t.Errorf("short string should pass through, got %q", got)
	}
	if got := truncate("abcdefghij", 5); got != "abcd…" {
		t.Errorf("truncate = %q, want %q", got, "abcd…")
	}
	// Multi-byte runes must not be cut mid-character.
	got := truncate("שלום עולם", 5)
	if len([]rune(got)) != 5 {
		t.Errorf("expected 5 runes, got %d (%q)", len([]rune(got)), got)
	}
}

func TestColorForStatus(t *testing.T) {
	cases := map[int]string{200: cGreen, 301: cCyan, 404: cYellow, 500: cRed, 0: cDim}
	for status, want := range cases {
		if got := colorForStatus(status); got != want {
			t.Errorf("colorForStatus(%d) = %q, want %q", status, got, want)
		}
	}
}
