package quota

import (
	"testing"
	"time"
)

func TestSettleFlowReleasesHold(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	tier := "test"
	ws := int64(1000)

	// 1. InsertHold ⇒ Used == estimate
	if err := s.InsertHold("c1", "0", "s1", tier, ws, 800, time.Now().Unix()+3600); err != nil {
		t.Fatalf("InsertHold: %v", err)
	}
	used, err := s.Used(tier, ws)
	if err != nil {
		t.Fatalf("Used after InsertHold: %v", err)
	}
	if used != 800 {
		t.Fatalf("assert1: Used=%d, want 800", used)
	}

	// 2. Settle replaces hold ⇒ Used == actual (not 800+500)
	if err := s.Settle("c1", "m1", "mac1", tier, ws, 500, "t1", "s1"); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	used, err = s.Used(tier, ws)
	if err != nil {
		t.Fatalf("Used after Settle: %v", err)
	}
	if used != 500 {
		t.Fatalf("assert2: Used=%d, want 500", used)
	}

	// 3. Reserve: Used(500)+estimate(600)=1100 > Limit(1000) ⇒ OK must be false
	res, err := s.Reserve(ReserveReq{
		Tier:        tier,
		WindowStart: ws,
		Estimate:    600,
		Limit:       1000,
		ExpiresAt:   time.Now().Unix() + 3600,
	})
	if err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if res.OK != (used+600 <= 1000) {
		t.Fatalf("assert3: OK=%v, expected %v (Used=%d, estimate=600, Limit=1000)",
			res.OK, used+600 <= 1000, used)
	}

	// 4. SweepExpiredHolds: c1 already settled ⇒ no expired holds ⇒ returns 0
	n, err := s.SweepExpiredHolds(time.Now().Unix() + 7200)
	if err != nil {
		t.Fatalf("SweepExpiredHolds: %v", err)
	}
	if n != 0 {
		t.Fatalf("assert4: swept=%d, want 0", n)
	}
}
