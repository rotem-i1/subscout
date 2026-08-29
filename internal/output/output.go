// Package output renders a run's results as a colored terminal table, JSON or
// CSV.
package output

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/rotem-i1/subscout/internal/probe"
)

// JSON writes an indented JSON document describing the results.
func JSON(w io.Writer, domain string, results []probe.Result) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(struct {
		Domain  string         `json:"domain"`
		Count   int            `json:"count"`
		Results []probe.Result `json:"results"`
	}{domain, len(results), results})
}

// CSV writes the results as CSV with a header row.
func CSV(w io.Writer, results []probe.Result) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"host", "alive", "status", "url", "redirect", "server", "title", "addrs"}); err != nil {
		return err
	}
	for _, r := range results {
		status := ""
		if r.Status != 0 {
			status = strconv.Itoa(r.Status)
		}
		if err := cw.Write([]string{
			r.Host,
			strconv.FormatBool(r.Alive),
			status,
			r.URL,
			r.Redirect,
			r.Server,
			r.Title,
			strings.Join(r.Addrs, " "),
		}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// ANSI colors, applied only when the caller asks for them.
const (
	cReset  = "\033[0m"
	cGreen  = "\033[32m"
	cCyan   = "\033[36m"
	cYellow = "\033[33m"
	cRed    = "\033[31m"
	cDim    = "\033[2m"
)

func colorForStatus(status int) string {
	switch {
	case status >= 200 && status < 300:
		return cGreen
	case status >= 300 && status < 400:
		return cCyan
	case status >= 400 && status < 500:
		return cYellow
	case status >= 500:
		return cRed
	default:
		return cDim
	}
}

// Table writes an aligned, optionally colored table. Hosts that resolved but
// serve no web content are shown with a "DNS" code and their addresses.
func Table(w io.Writer, results []probe.Result, useColor bool) {
	const codeW, srvW = 6, 16
	hostW := len("HOST")
	for _, r := range results {
		if n := len(r.Host); n > hostW {
			hostW = n
		}
	}
	if hostW > 40 {
		hostW = 40
	}

	fmt.Fprintf(w, "%-*s  %-*s  %-*s  %s\n", codeW, "CODE", hostW, "HOST", srvW, "SERVER", "TITLE / REDIRECT")
	for _, r := range results {
		code := "DNS"
		if r.Alive {
			code = strconv.Itoa(r.Status)
		}
		cell := fmt.Sprintf("%-*s", codeW, code)
		if useColor {
			c := cDim
			if r.Alive {
				c = colorForStatus(r.Status)
			}
			cell = c + cell + cReset
		}

		info := r.Title
		if r.Redirect != "" {
			arrow := "-> " + truncate(r.Redirect, 55)
			if info != "" {
				info = arrow + "  " + info
			} else {
				info = arrow
			}
		}
		if info == "" && !r.Alive {
			info = strings.Join(r.Addrs, ", ")
		}

		fmt.Fprintf(w, "%s  %-*s  %-*s  %s\n",
			cell, hostW, truncate(r.Host, hostW), srvW, truncate(r.Server, srvW), info)
	}
}

// truncate shortens s to at most n runes, adding an ellipsis when it cuts.
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return string(r[:n])
	}
	return string(r[:n-1]) + "…"
}
