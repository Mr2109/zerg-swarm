package main

import (
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

// TestCocoonTreeNoPIDIsUnknown —— 没有 pid 不等于挂了（2026-12-14 · GAP/设计 v0.7 §6）。
//
// 实测背景：示例虫茧茧跑在 fake 后端上，status 明确写「本后端不供进程 · alive=false」，
// 而 tree 以前一律报 dead ⇒ 两个健康服务被标 ✗ —— 判据面在编结论。
// 口径：拿不到 pid ⇒ unknown（判不了）；有 pid 但进程没了 ⇒ dead（真挂）。
func TestCocoonTreeNoPIDIsUnknown(t *testing.T) {
	svc := cocoon.ServiceSpec{Name: "api"}

	// ① 无 pid（fake 后端不供进程）⇒ unknown
	m := &cocoon.Meta{ID: "c1", PID: 0}
	if got := cocoonTreeServiceHealth(m, svc, false); got != treeUnknown {
		t.Fatalf("无 pid 应判 unknown，实得 %s", got)
	}

	// ② 有 pid 但进程已不在 ⇒ dead
	m2 := &cocoon.Meta{ID: "c2", PID: 42424242}
	if got := cocoonTreeServiceHealth(m2, svc, false); got != treeDead {
		t.Fatalf("有 pid 但进程没了应判 dead，实得 %s", got)
	}
}
