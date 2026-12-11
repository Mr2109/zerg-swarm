package outbudget

import (
	"strings"
	"testing"
)

func TestClampDefaults(t *testing.T) {
	if got := Clamp(0, 2048); got != 2048 {
		t.Fatalf("Clamp(0,2048)=%d, want 2048", got)
	}
	if got := Clamp(9999, 2048); got != 2048 {
		t.Fatalf("Clamp(9999,2048)=%d, want 2048", got)
	}
	if got := Clamp(1000, 2048); got != 1000 {
		t.Fatalf("Clamp(1000,2048)=%d, want 1000", got)
	}
}

func TestReserveIsMin(t *testing.T) {
	if got := Compute(262144, 1000, 4096).ReserveOut; got != 512 {
		t.Fatalf("Compute(262144,1000,4096).ReserveOut=%d, want 512", got)
	}
	if got := Compute(262144, 1000, 200).ReserveOut; got != 200 {
		t.Fatalf("Compute(262144,1000,200).ReserveOut=%d, want 200", got)
	}
}

func TestUsableInSubtracts(t *testing.T) {
	p := Compute(262144, 1000, 2048)
	want := 262144 - 512
	if p.UsableIn != want {
		t.Fatalf("Compute(262144,1000,2048).UsableIn=%d, want %d", p.UsableIn, want)
	}
}

func TestCompressHint(t *testing.T) {
	p := Compute(262144, 262000, 2048)
	if !strings.Contains(p.Why, "compress") {
		t.Fatalf("Compute(262144,262000,2048).Why=%q, want contains 'compress'", p.Why)
	}
}

func TestNoCtxInfo(t *testing.T) {
	p := Compute(0, 1000, 2048)
	if p.ReserveOut != 0 || p.UsableIn != 0 {
		t.Fatalf("Compute(0,...)={%d %d}, want ReserveOut=0 UsableIn=0", p.ReserveOut, p.UsableIn)
	}
	if !strings.Contains(p.Why, "不预占") {
		t.Fatalf("Compute(0,...).Why=%q, want contains '不预占'", p.Why)
	}
}
