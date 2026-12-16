package main

import (
	"testing"
	"time"
)

func TestParseWallclock(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want time.Duration
	}{
		{"seconds", "30s", 30 * time.Second},
		{"minutes", "2m", 2 * time.Minute},
		{"bare number is seconds", "90", 90 * time.Second},
	}
	for _, c := range cases {
		got, err := parseWallclock(c.in)
		if err != nil {
			t.Errorf("parseWallclock(%q) unexpected error: %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("parseWallclock(%q) = %v, want %v", c.in, got, c.want)
		}
	}

	for _, in := range []string{"", "abc"} {
		if got, err := parseWallclock(in); err == nil {
			t.Errorf("parseWallclock(%q) = %v, want error", in, got)
		}
	}
}
