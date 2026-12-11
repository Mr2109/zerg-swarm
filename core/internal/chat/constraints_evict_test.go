package chat

import (
	"testing"
)

// TestConstraintRegistryEvictsOldestWhenFull —— 表满**不再静默拒新**（2026-11-21）。
//
// 病灶：旧口径「老会话优先」= 表一满到 512，之后所有新会话的约束都不登记
// （实测日志 `会话已满(512)，拒绝为新会话新建登记`），工具预算/边界全线失效，只有重启才恢复。
// 新口径：按会话 id 的字典序（`chat_YYYYMMDD_HHMMSS_*` 即时间序）淘汰最老的一条，腾位给新会话。
func TestConstraintRegistryEvictsOldestWhenFull(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ZERG_STATE_DIR", "")
	old := constraintRegMaxSessions
	constraintRegMaxSessions = 2
	defer func() { constraintRegMaxSessions = old }()

	mk := func(canonical string) Constraint {
		return Constraint{ID: "C1", Canonical: canonical, SHA256: canonical}
	}
	// 两条老会话：id 字典序决定谁先被淘汰
	if n := registerConstraintsLocked("chat_20260101_000000_aaaa", []Constraint{mk("A")}); n != 1 {
		t.Fatalf("首条应登记成功，实得 %d", n)
	}
	if n := registerConstraintsLocked("chat_20260102_000000_bbbb", []Constraint{mk("B")}); n != 1 {
		t.Fatalf("第二条应登记成功，实得 %d", n)
	}
	// 第三条：表已满（2/2）⇒ 应淘汰最老的 20260101，并登记成功（旧口径这里返回 0）
	if n := registerConstraintsLocked("chat_20260103_000000_cccc", []Constraint{mk("C")}); n != 1 {
		t.Fatalf("表满时新会话应淘汰最老并登记成功（旧口径会返回 0），实得 %d", n)
	}
	m := loadConstraintRegistryLocked()
	if _, ok := m["chat_20260101_000000_aaaa"]; ok {
		t.Fatalf("最老会话应被淘汰，实际仍在表里：%v", keysOf(m))
	}
	if _, ok := m["chat_20260103_000000_cccc"]; !ok {
		t.Fatalf("新会话应已登记，实际不在表里：%v", keysOf(m))
	}
	if len(m) > 2 {
		t.Fatalf("淘汰后应不超上限 2，实得 %d", len(m))
	}
}

func keysOf(m map[string][]Constraint) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
