package quota

import "testing"

func TestFlowSmoke(t *testing.T) {
	cfg := Config{
		Tiers:  map[string]TierConfig{"expensive": {Daily: 1000}},
		Models: map[string]string{"m1": "expensive"},
	}
	rl, err := ResolveLimit(&cfg, "m1", "pc01", "daily")
	if err != nil {
		t.Fatalf("ResolveLimit err: %v", err)
	}
	if rl.Limit != 1000 || !rl.Known {
		t.Fatalf("ResolveLimit = %+v, want Limit=1000 Known=true", rl)
	}

	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open err: %v", err)
	}
	defer s.Close()

	if err := s.InsertHold("c1", "1234", "sess1", "expensive", 0, 600, 9999999999); err != nil {
		t.Fatalf("InsertHold c1 err: %v", err)
	}
	used, err := s.Used("expensive", 0)
	if err != nil {
		t.Fatalf("Used after hold err: %v", err)
	}
	if used != 600 {
		t.Fatalf("Used after hold = %d, want 600", used)
	}

	if err := s.Settle("c1", "m1", "pc01", "expensive", 0, 500, "t1", "s1"); err != nil {
		t.Fatalf("Settle c1 err: %v", err)
	}
	used, err = s.Used("expensive", 0)
	if err != nil {
		t.Fatalf("Used after settle err: %v", err)
	}
	if used != 500 {
		t.Fatalf("Used after settle = %d, want 500", used)
	}

	if err := s.InsertHold("c2", "1234", "sess1", "expensive", 0, 600, 9999999999); err != nil {
		t.Fatalf("InsertHold c2 err: %v", err)
	}
	used, err = s.Used("expensive", 0)
	if err != nil {
		t.Fatalf("Used before decide err: %v", err)
	}
	d := Decide(cfg.Tiers["expensive"], 0, func(Window) int64 { return used }, 600, false)
	if d.Allow || d.Cause != "limit_exceeded" {
		t.Fatalf("Decide = %+v, want Allow=false Cause=limit_exceeded", d)
	}
}
