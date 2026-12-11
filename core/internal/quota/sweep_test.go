package quota

import (
	"testing"
	"time"
)

func TestSweepExpiredHolds_RemovesExpiredKeepsLive(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	const tier = "t1"
	const start = int64(100)

	if err := s.InsertHold("h-exp", "pid", "sess", tier, start, 500, 100); err != nil {
		t.Fatalf("InsertHold expired: %v", err)
	}
	liveExp := time.Now().Unix() + 100000
	if err := s.InsertHold("h-live", "pid", "sess", tier, start, 700, liveExp); err != nil {
		t.Fatalf("InsertHold live: %v", err)
	}

	n, err := s.SweepExpiredHolds(1000)
	if err != nil {
		t.Fatalf("SweepExpiredHolds: %v", err)
	}
	if n != 1 {
		t.Errorf("SweepExpiredHolds 返回 %d，期望 1", n)
	}

	used, err := s.Used(tier, start)
	if err != nil {
		t.Fatalf("Used: %v", err)
	}
	if used != 700 {
		t.Errorf("Used(tier,start)=%d，期望 700", used)
	}
}

func TestSweepAndReport_FreesEstimateSum(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	const tier = "t2"
	const start = int64(100)

	if err := s.InsertHold("h-exp", "pid", "sess", tier, start, 500, 100); err != nil {
		t.Fatalf("InsertHold expired: %v", err)
	}
	liveExp := time.Now().Unix() + 100000
	if err := s.InsertHold("h-live", "pid", "sess", tier, start, 700, liveExp); err != nil {
		t.Fatalf("InsertHold live: %v", err)
	}

	freed, err := s.SweepAndReport(1000)
	if err != nil {
		t.Fatalf("SweepAndReport: %v", err)
	}
	if freed != 500 {
		t.Errorf("SweepAndReport freed=%d，期望 500", freed)
	}
}

func TestSweep_NoExpired_NothingRemoved(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	n, err := s.SweepExpiredHolds(1000)
	if err != nil {
		t.Fatalf("SweepExpiredHolds empty: %v", err)
	}
	if n != 0 {
		t.Errorf("空库 SweepExpiredHolds 返回 %d，期望 0", n)
	}
	freed, err := s.SweepAndReport(1000)
	if err != nil {
		t.Fatalf("SweepAndReport empty: %v", err)
	}
	if freed != 0 {
		t.Errorf("空库 SweepAndReport freed=%d，期望 0", freed)
	}
	s.Close()

	s2, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s2.Close()

	liveExp := time.Now().Unix() + 100000
	if err := s2.InsertHold("h-live", "pid", "sess", "t3", 100, 700, liveExp); err != nil {
		t.Fatalf("InsertHold: %v", err)
	}
	n2, err := s2.SweepExpiredHolds(1000)
	if err != nil {
		t.Fatalf("SweepExpiredHolds: %v", err)
	}
	if n2 != 0 {
		t.Errorf("全未过期 SweepExpiredHolds 返回 %d，期望 0", n2)
	}
	freed2, err := s2.SweepAndReport(1000)
	if err != nil {
		t.Fatalf("SweepAndReport: %v", err)
	}
	if freed2 != 0 {
		t.Errorf("全未过期 SweepAndReport freed=%d，期望 0", freed2)
	}
}
