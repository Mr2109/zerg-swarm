package pardispatch

import "testing"

// helper: is id in the Start slice?
func contains(s []string, id string) bool {
	for _, x := range s {
		if x == id {
			return true
		}
	}
	return false
}

func TestDecide(t *testing.T) {
	t.Run("same_card_serial", func(t *testing.T) {
		jobs := []Job{
			{ID: "a", Machine: "m1", Card: "c1", NeedGB: 10},
			{ID: "b", Machine: "m1", Card: "c1", NeedGB: 10},
		}
		states := []MachineState{{Name: "m1", MemFreeGB: 100}}
		d := Decide(jobs, states, 0)

		if !contains(d.Start, "a") {
			t.Fatalf("expected a in Start, got Start=%v", d.Start)
		}
		if contains(d.Start, "b") {
			t.Fatalf("expected b NOT in Start, got Start=%v", d.Start)
		}
		if got := d.Reasons["b"]; got != "same_card_serial" {
			t.Fatalf("expected reason same_card_serial for b, got %q", got)
		}
	})

	t.Run("different_cards_parallel", func(t *testing.T) {
		jobs := []Job{
			{ID: "a", Machine: "m1", Card: "c1", NeedGB: 10},
			{ID: "b", Machine: "m1", Card: "c2", NeedGB: 10},
		}
		states := []MachineState{{Name: "m1", MemFreeGB: 100}}
		d := Decide(jobs, states, 0)

		if !contains(d.Start, "a") || !contains(d.Start, "b") {
			t.Fatalf("expected both a and b in Start, got Start=%v", d.Start)
		}
	})

	t.Run("insufficient_memory", func(t *testing.T) {
		jobs := []Job{
			{ID: "a", Machine: "m1", Card: "c1", NeedGB: 60},
		}
		states := []MachineState{{Name: "m1", MemFreeGB: 40}}
		d := Decide(jobs, states, 0)

		if contains(d.Start, "a") {
			t.Fatalf("expected a NOT in Start, got Start=%v", d.Start)
		}
		if got := d.Reasons["a"]; got != "insufficient_memory" {
			t.Fatalf("expected reason insufficient_memory for a, got %q", got)
		}
	})

	t.Run("parallel_limit", func(t *testing.T) {
		jobs := []Job{
			{ID: "a", Machine: "m1", Card: "c1", NeedGB: 10},
			{ID: "b", Machine: "m2", Card: "c1", NeedGB: 10},
		}
		states := []MachineState{
			{Name: "m1", MemFreeGB: 100},
			{Name: "m2", MemFreeGB: 100},
		}
		d := Decide(jobs, states, 1)

		if len(d.Start) != 1 {
			t.Fatalf("expected exactly 1 Start, got Start=%v", d.Start)
		}
		if got := d.Reasons["b"]; got != "parallel_limit" {
			t.Fatalf("expected reason parallel_limit for b, got %q", got)
		}
	})

	t.Run("mem_decays_within_call", func(t *testing.T) {
		jobs := []Job{
			{ID: "a", Machine: "m1", Card: "c1", NeedGB: 30},
			{ID: "b", Machine: "m1", Card: "c2", NeedGB: 30},
		}
		states := []MachineState{{Name: "m1", MemFreeGB: 50}}
		d := Decide(jobs, states, 0)

		if !contains(d.Start, "a") {
			t.Fatalf("expected a in Start, got Start=%v", d.Start)
		}
		if contains(d.Start, "b") {
			t.Fatalf("expected b NOT in Start (memory decayed), got Start=%v", d.Start)
		}
		if got := d.Reasons["b"]; got != "insufficient_memory" {
			t.Fatalf("expected reason insufficient_memory for b, got %q", got)
		}
	})

	t.Run("machine_unknown", func(t *testing.T) {
		jobs := []Job{
			{ID: "a", Machine: "ghost", Card: "c1", NeedGB: 10},
		}
		states := []MachineState{{Name: "m1", MemFreeGB: 100}}
		d := Decide(jobs, states, 0)

		if contains(d.Start, "a") {
			t.Fatalf("expected a NOT in Start, got Start=%v", d.Start)
		}
		if got := d.Reasons["a"]; got != "machine_unknown" {
			t.Fatalf("expected reason machine_unknown for a, got %q", got)
		}
	})

	t.Run("card_busy", func(t *testing.T) {
		jobs := []Job{
			{ID: "a", Machine: "m1", Card: "c1", NeedGB: 10},
		}
		states := []MachineState{{Name: "m1", MemFreeGB: 100, BusyCards: map[string]bool{"c1": true}}}
		d := Decide(jobs, states, 0)

		if contains(d.Start, "a") {
			t.Fatalf("expected a NOT in Start, got Start=%v", d.Start)
		}
		if got := d.Reasons["a"]; got != "card_busy" {
			t.Fatalf("expected reason card_busy for a, got %q", got)
		}
	})
}
