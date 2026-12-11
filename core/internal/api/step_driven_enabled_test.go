package api

import "testing"

func TestStepDrivenEnabled(t *testing.T) {
	// 1. "on" ⇒ true
	t.Setenv("ZERG_STEP_DRIVEN", "on")
	if !stepDrivenEnabled() {
		t.Fatal(`assertion 1: "on" should be true`)
	}

	// 2. "  ON  " ⇒ true (trim + lower)
	t.Setenv("ZERG_STEP_DRIVEN", "  ON  ")
	if !stepDrivenEnabled() {
		t.Fatal(`assertion 2: "  ON  " should be true`)
	}

	// 3. "1" / "true" / "yes" ⇒ all true
	for _, v := range []string{"1", "true", "yes"} {
		t.Setenv("ZERG_STEP_DRIVEN", v)
		if !stepDrivenEnabled() {
			t.Fatalf(`assertion 3: %q should be true`, v)
		}
	}

	// 4. "" ⇒ false
	t.Setenv("ZERG_STEP_DRIVEN", "")
	if stepDrivenEnabled() {
		t.Fatal(`assertion 4: "" should be false`)
	}

	// 5. "off" / "0" / "随便写" ⇒ all false
	for _, v := range []string{"off", "0", "随便写"} {
		t.Setenv("ZERG_STEP_DRIVEN", v)
		if stepDrivenEnabled() {
			t.Fatalf(`assertion 5: %q should be false`, v)
		}
	}
}
