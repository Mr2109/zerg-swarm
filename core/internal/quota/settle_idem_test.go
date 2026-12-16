package quota

import (
	"path/filepath"
	"testing"
	"time"
)

// TestSettleIdempotentByCallID 钉住结算幂等：同一 callID 重复结算不许双记。
// 真实语义（见 store.go Settle）：先 DELETE hold，再 INSERT OR IGNORE INTO usage；
// usage 以 call_id 去重 ⇒ 重复结算被忽略，已结算的 actual 不被后一次覆盖。
func TestSettleIdempotentByCallID(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "quota.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	const windowStart int64 = 1000
	expiresAt := time.Now().Unix() + 3600

	// 断言 1：InsertHold(est 400, 活跃) + Settle(actual 300) ⇒ Used == 300
	if err := s.InsertHold("c1", "pid", "sess", "tX", windowStart, 400, expiresAt); err != nil {
		t.Fatalf("InsertHold: %v", err)
	}
	if err := s.Settle("c1", "m", "pc", "tX", windowStart, 300, "t", "s"); err != nil {
		t.Fatalf("Settle#1: %v", err)
	}
	used, err := s.Used("tX", windowStart)
	if err != nil {
		t.Fatalf("Used#1: %v", err)
	}
	if used != 300 {
		t.Fatalf("assert1: Used = %d, want 300", used)
	}

	// 断言 2：再结算同一条（actual 仍 300）⇒ Used 仍是 300，不变成 600
	if err := s.Settle("c1", "m", "pc", "tX", windowStart, 300, "t", "s"); err != nil {
		t.Fatalf("Settle#2: %v", err)
	}
	used, err = s.Used("tX", windowStart)
	if err != nil {
		t.Fatalf("Used#2: %v", err)
	}
	if used != 300 {
		t.Fatalf("assert2: Used = %d, want 300 (idempotent, not 600)", used)
	}

	// 断言 3：换一个 actual=999 再结算 ⇒ Used 仍应是 300。
	// 真实语义 = 忽略（INSERT OR IGNORE 对已存在 call_id 不更新，已结算的不被覆盖）。
	if err := s.Settle("c1", "m", "pc", "tX", windowStart, 999, "t", "s"); err != nil {
		t.Fatalf("Settle#3: %v", err)
	}
	used, err = s.Used("tX", windowStart)
	if err != nil {
		t.Fatalf("Used#3: %v", err)
	}
	if used != 300 {
		t.Fatalf("assert3: Used = %d, want 300 (settle ignores re-settle, does not overwrite)", used)
	}
}
