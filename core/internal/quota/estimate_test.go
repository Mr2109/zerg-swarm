package quota

import "testing"

func TestEstimateFor(t *testing.T) {
	if got := EstimateFor(0); got != 4096 {
		t.Fatalf("EstimateFor(0) = %d, want 4096", got)
	}
	if got := EstimateFor(-5); got != 4096 {
		t.Fatalf("EstimateFor(-5) = %d, want 4096", got)
	}
	if got := EstimateFor(100); got != 256 {
		t.Fatalf("EstimateFor(100) = %d, want 256", got)
	}
}

func TestFirstRound(t *testing.T) {
	if !FirstRound(0) {
		t.Fatal("FirstRound(0) should be true")
	}
	if FirstRound(5000) {
		t.Fatal("FirstRound(5000) should be false")
	}
}
