package quota

import (
	"testing"
	"time"
)

func TestUsedEmpty(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	used, err := s.Used("t1", 100)
	if err != nil {
		t.Fatal(err)
	}
	if used != 0 {
		t.Fatalf("判据1: expected 0, got %d", used)
	}
}

func TestInsertHoldAndRelease(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	future := time.Now().Unix() + 3600
	if err := s.InsertHold("c1", "pid1", "sess1", "t1", 100, 600, future); err != nil {
		t.Fatal(err)
	}

	used, err := s.Used("t1", 100)
	if err != nil {
		t.Fatal(err)
	}
	if used != 600 {
		t.Fatalf("判据2a: expected 600, got %d", used)
	}

	if err := s.ReleaseHold("c1"); err != nil {
		t.Fatal(err)
	}
	used, err = s.Used("t1", 100)
	if err != nil {
		t.Fatal(err)
	}
	if used != 0 {
		t.Fatalf("判据2b: expected 0, got %d", used)
	}
}

func TestExpiredHoldNotCounted(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	past := time.Now().Unix() - 100
	if err := s.InsertHold("c2", "pid1", "sess1", "t1", 100, 500, past); err != nil {
		t.Fatal(err)
	}

	used, err := s.Used("t1", 100)
	if err != nil {
		t.Fatal(err)
	}
	if used != 0 {
		t.Fatalf("判据3: expected 0, got %d", used)
	}
}

func TestSettleIdempotent(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	future := time.Now().Unix() + 3600
	if err := s.InsertHold("c3", "pid1", "sess1", "t1", 100, 600, future); err != nil {
		t.Fatal(err)
	}

	if err := s.Settle("c3", "m1", "mac1", "t1", 100, 60, "task1", "sess1"); err != nil {
		t.Fatal(err)
	}

	used, err := s.Used("t1", 100)
	if err != nil {
		t.Fatal(err)
	}
	if used != 60 {
		t.Fatalf("判据4a: expected 60, got %d", used)
	}

	// 重复 Settle 同 callID ⇒ Used 不变（幂等）
	if err := s.Settle("c3", "m1", "mac1", "t1", 100, 60, "task1", "sess1"); err != nil {
		t.Fatal(err)
	}
	used, err = s.Used("t1", 100)
	if err != nil {
		t.Fatal(err)
	}
	if used != 60 {
		t.Fatalf("判据4b: expected 60 (idempotent), got %d", used)
	}
}

func TestReconcile(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	// 先让 DB Used=60（通过 Settle 写入 actual 行）
	if err := s.Settle("c4", "m1", "mac1", "t1", 100, 60, "task1", "sess1"); err != nil {
		t.Fatal(err)
	}

	diff, err := s.Reconcile("t1", 100, 100)
	if err != nil {
		t.Fatal(err)
	}
	if diff != 40 {
		t.Fatalf("判据5: expected 40, got %d", diff)
	}
}
