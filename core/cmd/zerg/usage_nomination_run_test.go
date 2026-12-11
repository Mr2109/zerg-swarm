package main

import (
	"strings"
	"testing"
)

func TestRunUsageNomination(t *testing.T) {
	// Assertion 1: task done returns 2 and errb contains "下一步"
	var out, errb strings.Builder
	rc := run([]string{"task", "done"}, &out, &errb)
	if rc != 2 {
		t.Fatalf("assertion 1: expected rc=2, got %d", rc)
	}
	if !strings.Contains(errb.String(), "下一步") {
		t.Fatalf("assertion 1: errb does not contain \"下一步\"")
	}

	// Assertion 2: "下一步" appears exactly once (no duplicate nomination)
	if strings.Count(errb.String(), "下一步") != 1 {
		t.Fatalf("assertion 2: \"下一步\" count = %d, expected 1", strings.Count(errb.String(), "下一步"))
	}

	// Assertion 3: bogus flag returns 2 and errb2 contains "下一步"
	var out2, errb2 strings.Builder
	rc2 := run([]string{"--bogus-flag-xyz"}, &out2, &errb2)
	if rc2 != 2 {
		t.Fatalf("assertion 3: expected rc=2, got %d", rc2)
	}
	if !strings.Contains(errb2.String(), "下一步") {
		t.Fatalf("assertion 3: errb2 does not contain \"下一步\"")
	}
}
