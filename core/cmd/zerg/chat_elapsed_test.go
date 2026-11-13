package main

import (
	"testing"
	"time"
)

func TestElapsedBanner(t *testing.T) {
	t.Run("normal", func(t *testing.T) {
		got := elapsedBanner(90*time.Second, 7)
		want := "【耗时】90s · 轮次 7"
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("rounds zero", func(t *testing.T) {
		got := elapsedBanner(90*time.Second, 0)
		want := "【耗时】90s · 轮次 0"
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})
}
