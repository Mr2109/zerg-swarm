package api

import "testing"

func TestIssueStatusOf(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"failed", "dead"},
		{"cancelled", "dead"},
		{"paused", "queued"},
		{"waiting_retry", "retry"},
		{"totally_unknown_value", "unknown"},
		{"queued", "queued"},
	}
	for _, c := range cases {
		got := issueStatusOf(c.in)
		if got != c.want {
			t.Errorf("issueStatusOf(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
