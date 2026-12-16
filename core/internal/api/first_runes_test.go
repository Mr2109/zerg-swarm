package api

import "testing"

func TestFirstRunes(t *testing.T) {
	cases := []struct {
		in   string
		n    int
		want string
	}{
		{"abcdef", 3, "abc"},
		{"abc", 10, "abc"},
		{"中文字", 2, "中文"},
		{"中文字", 10, "中文字"},
	}
	for _, c := range cases {
		got := firstRunes(c.in, c.n)
		if got != c.want {
			t.Errorf("firstRunes(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}
