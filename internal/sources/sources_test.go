package sources

import (
	"reflect"
	"testing"
)

func TestMergeNormalizesAndFilters(t *testing.T) {
	const domain = "example.com"
	in := []string{
		"WWW.Example.com",                  // case-folded
		"*.example.com",                    // wildcard -> apex
		"api.example.com:443",              // port stripped
		"foo.example.com\nbar.example.com", // multi-host field
		"https://a.b.example.com/path",     // scheme + path stripped
		"  admin.example.com.  ",           // padding + trailing dot
		"example.com",                      // apex kept
		"notexample.com",                   // sibling, must be rejected
		"evil.com",                         // unrelated, rejected
		"bad host.example.com",             // space -> split, "host.example.com" valid, "bad" dropped
	}
	want := []string{
		"a.b.example.com",
		"admin.example.com",
		"api.example.com",
		"bar.example.com",
		"example.com",
		"foo.example.com",
		"host.example.com",
		"www.example.com",
	}
	got := Merge(domain, in)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Merge mismatch:\n got: %v\nwant: %v", got, want)
	}
}

func TestCleanRejectsLookalikes(t *testing.T) {
	const domain = "example.com"
	for _, raw := range []string{"notexample.com", "example.com.evil.com", "example.org", ""} {
		if h, ok := clean(raw, domain); ok {
			t.Errorf("clean(%q) unexpectedly accepted as %q", raw, h)
		}
	}
	for _, raw := range []string{"a.example.com", "EXAMPLE.COM", "x.y.example.com"} {
		if _, ok := clean(raw, domain); !ok {
			t.Errorf("clean(%q) unexpectedly rejected", raw)
		}
	}
}
