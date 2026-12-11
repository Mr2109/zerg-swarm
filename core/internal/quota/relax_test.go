package quota

import (
	"testing"
	"time"
)

func TestRelax(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	// 判据 1: AddRelax(ttl=3600) 后 ActiveRelax(now) ⇒ ok=true 且 limit 对得上
	// ★ 2026-12-09 修正：AddRelax 内部用真实 time.Now() 算 expires_at ⇒ 基准必须一致，
	//   原来用合成值 1000000 会让「已过期」判据恒为 false（永远没到期）。
	now := time.Now().Unix()
	if err := s.AddRelax("m1", "w1", 50, 3600, "test", "me"); err != nil {
		t.Fatal(err)
	}
	limit, ok, err := s.ActiveRelax("m1", "w1", now)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || limit != 50 {
		t.Fatalf("判据1: ok=%v limit=%d", ok, limit)
	}

	// 判据 2: ActiveRelax(now + 9999)（已过期）⇒ ok=false
	_, ok, err = s.ActiveRelax("m1", "w1", now+9999)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("判据2: 已过期应 ok=false")
	}

	// 判据 3: 同 model+window 再加一条 limit 不同的 ⇒ ActiveRelax 返回新的那条（覆盖而非并存）
	if err := s.AddRelax("m1", "w1", 99, 3600, "override", "me"); err != nil {
		t.Fatal(err)
	}
	limit, ok, err = s.ActiveRelax("m1", "w1", now)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || limit != 99 {
		t.Fatalf("判据3: ok=%v limit=%d", ok, limit)
	}
}
