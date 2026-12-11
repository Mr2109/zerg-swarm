package api

import (
	"math"
	"testing"
)

func TestItoa64ExtremeValues(t *testing.T) {
	tests := []struct {
		in   int64
		want string
	}{
		{math.MinInt64, "-9223372036854775808"},
		{math.MaxInt64, "9223372036854775807"},
		{-1, "-1"},
		{9, "9"},
	}
	for _, c := range tests {
		if got := itoa64(c.in); got != c.want {
			t.Fatalf("itoa64(%d) = %q, want %q", c.in, got, c.want)
		}
	}
}
