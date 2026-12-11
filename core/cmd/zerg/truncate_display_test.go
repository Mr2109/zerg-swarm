package main

import "testing"

func TestTruncateDisplay(t *testing.T) {
	cases := []struct {
		in   string
		n    int
		want string
	}{
		{"abcdef", 3, "abc…"},
		{"abc", 3, "abc"},
		{"中文字", 2, "中文…"},
		{"", 5, ""},
	}
	for _, c := range cases {
		got := truncateDisplay(c.in, c.n)
		if got != c.want {
			t.Errorf("truncateDisplay(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}
