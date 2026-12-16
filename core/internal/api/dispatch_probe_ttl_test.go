package api

import (
	"testing"
	"time"
)

func TestProbeTTLFromEnv(t *testing.T) {
	t.Run("valid_env_value", func(t *testing.T) {
		t.Setenv("ZERG_PROBE_TTL_S", "3")
		got := probeTTLFromEnv()
		if got != 3*time.Second {
			t.Fatalf("want 3s, got %v", got)
		}
	})

	t.Run("invalid_env_falls_back_to_default", func(t *testing.T) {
		t.Setenv("ZERG_PROBE_TTL_S", "abc")
		got := probeTTLFromEnv()
		if got != 15*time.Second {
			t.Fatalf("want 15s (default), got %v", got)
		}
	})
}
