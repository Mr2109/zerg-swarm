package api

import "testing"

func TestContainsKind(t *testing.T) {
	if !containsKind("round_timeout", "timeout") {
		t.Fatal("assert1: expected true")
	}
	if !containsKind("运行超时", "timeout", "超时") {
		t.Fatal("assert2: expected true")
	}
	if containsKind("natural", "timeout", "超时") {
		t.Fatal("assert3: expected false")
	}
	if !containsKind("xpartialx", "partial") {
		t.Fatal("assert4: expected true")
	}
}

func TestFirstEvidenceToken(t *testing.T) {
	if got := firstEvidenceToken("cmd=zerg code find x"); got != "cmd=zerg" {
		t.Fatalf("assert5a: got %q, want %q", got, "cmd=zerg")
	}
	if got := firstEvidenceToken(""); got != "" {
		t.Fatalf("assert5b: got %q, want %q", got, "")
	}
}
