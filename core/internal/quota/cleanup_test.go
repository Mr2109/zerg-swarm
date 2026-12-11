package quota

import (
	"testing"
	"time"
)

func TestPurgeBefore_RemovesOldKeepsNew(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	const tier = "t1"
	// 两条 actual：window_start=100 与 9999
	if err := s.Settle("c1", "m", "mac", tier, 100, 500, "task", "sess"); err != nil {
		t.Fatalf("Settle c1: %v", err)
	}
	if err := s.Settle("c2", "m", "mac", tier, 9999, 700, "task", "sess"); err != nil {
		t.Fatalf("Settle c2: %v", err)
	}

	// 判据 1+2：PurgeBefore(1000) 删 1 条，返回值 == 1
	n, err := s.PurgeBefore(1000)
	if err != nil {
		t.Fatalf("PurgeBefore: %v", err)
	}
	if n != 1 {
		t.Errorf("PurgeBefore 返回 %d，期望 1", n)
	}

	// 判据 1：window_start=9999 那条仍在
	used, err := s.Used(tier, 9999)
	if err != nil {
		t.Fatalf("Used: %v", err)
	}
	if used <= 0 {
		t.Errorf("Used(tier,9999)=%d，期望 >0（9999 那条应保留）", used)
	}
}

func TestPurgeBefore_ClearsHold(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	const tier = "t2"
	now := time.Now().Unix()
	// 判据 3：插一条 hold（window_start=100），expiresAt 设未来使 Used 能算到它
	if err := s.InsertHold("h1", "pid", "sess", tier, 100, 300, now+3600); err != nil {
		t.Fatalf("InsertHold: %v", err)
	}
	// 前置：确认 hold 确实被 Used 计入
	before, err := s.Used(tier, 100)
	if err != nil {
		t.Fatalf("Used before: %v", err)
	}
	if before <= 0 {
		t.Fatalf("前置：Used(tier,100)=%d，期望 >0（hold 应被计入）", before)
	}

	if _, err := s.PurgeBefore(1000); err != nil {
		t.Fatalf("PurgeBefore: %v", err)
	}

	// 判据 3：PurgeBefore(1000) 后 Used 不含它
	after, err := s.Used(tier, 100)
	if err != nil {
		t.Fatalf("Used after: %v", err)
	}
	if after != 0 {
		t.Errorf("PurgeBefore 后 Used(tier,100)=%d，期望 0（hold 应被清）", after)
	}
}
