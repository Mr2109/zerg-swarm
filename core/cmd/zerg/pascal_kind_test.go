package main

import "testing"

func TestPascalKind(t *testing.T) {
	// 1. task terminate → TaskTerminate
	if got := pascalKind([]string{"task", "terminate"}); got != "TaskTerminate" {
		t.Errorf("pascalKind([task,terminate]) = %q, want %q", got, "TaskTerminate")
	}

	// 2. chat → Chat
	if got := pascalKind([]string{"chat"}); got != "Chat" {
		t.Errorf("pascalKind([chat]) = %q, want %q", got, "Chat")
	}

	// 3. gate check check-doc-name → starts with "GateCheck"
	got3 := pascalKind([]string{"gate", "check", "check-doc-name"})
	if len(got3) < 9 || got3[:9] != "GateCheck" {
		t.Errorf("pascalKind([gate,check,check-doc-name]) = %q, want prefix %q", got3, "GateCheck")
	}

	// 4. nil → ""
	if got := pascalKind(nil); got != "" {
		t.Errorf("pascalKind(nil) = %q, want %q", got, "")
	}
}
