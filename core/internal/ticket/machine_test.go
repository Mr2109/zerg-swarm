// 文件 core/internal/ticket/machine_test.go
//
// 指挥件八态状态机的边界与真值表测试。
package ticket

import (
	"strings"
	"testing"
)

// allStates 是八态的固定枚举顺序（测试内部使用）。
func allStates() []State {
	return []State{
		drafted, submitted, accepted, running,
		done, rejected, failed, expired,
	}
}

// allowedPairs 是规则 31 的合法迁移真值表（字面量）。
// 除这些（from,to）之外，其余 64 组全部非法。
func allowedPairs() map[[2]State]bool {
	return map[[2]State]bool{
		{drafted, submitted}:  true,
		{drafted, expired}:    true,
		{submitted, accepted}: true,
		{submitted, rejected}: true,
		{submitted, expired}:  true,
		{accepted, running}:   true,
		{accepted, failed}:    true,
		{accepted, expired}:   true,
		{running, done}:       true,
		{running, failed}:     true,
		{running, expired}:    true,
	}
}

// TestAllowedMatrix 把 8×8=64 组迁移全枚举，逐组断言 Allowed 与真值表一致。
func TestAllowedMatrix(t *testing.T) {
	states := allStates()
	pairs := allowedPairs()
	if len(states) != 8 {
		t.Fatalf("状态数应为 8，实际 %d", len(states))
	}
	for _, from := range states {
		for _, to := range states {
			want := pairs[[2]State{from, to}]
			if got := Allowed(from, to); got != want {
				t.Errorf("Allowed(%q, %q) = %v, 期望 %v", from, to, got, want)
			}
		}
	}
}

// TestTerminalNoOutgoing 四个终态各试 8 个目标，必须全部 false。
func TestTerminalNoOutgoing(t *testing.T) {
	states := allStates()
	for _, term := range []State{done, rejected, failed, expired} {
		if !Terminal(term) {
			t.Fatalf("Terminal(%q) = false, 期望终态为 true", term)
		}
		for _, to := range states {
			if Allowed(term, to) {
				t.Errorf("终态 %q → %q 不应允许", term, to)
			}
		}
	}
}

// TestTransitionError 非法迁移返回错误，且错误文本含两个状态名。
func TestTransitionError(t *testing.T) {
	got, err := Transition(running, submitted)
	if err == nil {
		t.Fatalf("Transition(running, submitted) 期望错误，实际 nil")
	}
	if got != running {
		t.Errorf("非法迁移应返回原状态 %q，实际 %q", running, got)
	}
	if !strings.Contains(err.Error(), string(running)) ||
		!strings.Contains(err.Error(), string(submitted)) {
		t.Errorf("错误文本 %q 须同时含 %q 与 %q", err.Error(), running, submitted)
	}
}

// TestDangling 造 4 条：一条 done 很旧、一条 running 很旧、
// 一条 running 很新、一条 expired 很旧 ⇒ 只返回那条 running 很旧。
func TestDangling(t *testing.T) {
	const staleAfter = int64(100)
	const now = int64(1000)
	ts := []Ticket{
		{ID: "d0-old-done", State: done, At: 0},         // 很旧但是终态
		{ID: "r0-old-running", State: running, At: 0},   // 很旧非终态 → 悬空
		{ID: "r1-new-running", State: running, At: 950}, // 很新非终态 → 不悬空
		{ID: "e0-old-expired", State: expired, At: 0},   // 很旧但是终态
	}
	got := Dangling(ts, staleAfter, now)
	want := []string{"r0-old-running"}
	if len(got) != len(want) {
		t.Fatalf("Dangling = %#v, 期望 %#v", got, want)
	}
	if len(got) > 0 && got[0] != want[0] {
		t.Errorf("Dangling = %q, 期望 %q", got[0], want[0])
	}
}

// TestDanglingSorted 多条悬空时按 ID 升序返回。
func TestDanglingSorted(t *testing.T) {
	const staleAfter = int64(100)
	const now = int64(1000)
	ts := []Ticket{
		{ID: "charlie", State: running, At: 0},
		{ID: "alpha", State: submitted, At: 0},
		{ID: "bravo", State: accepted, At: 0},
		{ID: "delta-done", State: done, At: 0},    // 终态被排除
		{ID: "zeta-new", State: running, At: 999}, // 太新被排除
	}
	got := Dangling(ts, staleAfter, now)
	want := []string{"alpha", "bravo", "charlie"}
	if len(got) != len(want) {
		t.Fatalf("Dangling = %#v, 期望 %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Dangling[%d] = %q, 期望 %q", i, got[i], want[i])
		}
	}
}
