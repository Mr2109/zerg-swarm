package loopcore

import (
	"fmt"
	"testing"
)

// ★ 2026-12-10（Mr2109 开工 · 设计稿 v0.4 · D2）：只读勘察**不许**被判空转。
//
// 病（实测）：R2B-1210113102 跑 10 轮、20 次工具调用、参数全不同，仍被 `no_progress` 掐死退 9
// —— 因为族级空转只在**写盘**时清零。今晚 5 路 lanes 死于此。
//
// 判据：每轮换参数、每轮拿到**新内容**（指纹不同）⇒ 永远不判停滞。
func TestProgressGateReadOnlyExplorationIsNotStall(t *testing.T) {
	g := newProgressGate()
	for i := 0; i < 20; i++ {
		keys := []string{fmt.Sprintf("code_show|/pkg/f%d.go", i)}
		fps := []string{fmt.Sprintf("fp-%d", i)}
		stop, idle := g.ObserveRound(keys, fps, 0)
		if stop || idle != 0 {
			t.Fatalf("第 %d 轮：只读勘察拿到了新内容，不该判停滞（stop=%v idle=%d）", i+1, stop, idle)
		}
	}
}

// 反向：参数每轮都换、但**结果一模一样**（典型打转）⇒ 必须判停滞。
func TestProgressGateSameResultSpinningIsStall(t *testing.T) {
	g := newProgressGate()
	var last bool
	for i := 0; i < NoProgressFamilyRoundLimit+2; i++ {
		// 同一目标反复读、每次结果一模一样 = 真打转。
		// （读不同文件属正常勘察：内容不同 ⇒ 指纹不同 ⇒ 算进展，见上一条用例）
		keys := []string{fmt.Sprintf(`code_show|{"path":"/pkg/f.go","ctx":%d}`, i)} // 参数微变，目标同一件
		fps := []string{"same-content"}                                             // 内容没变
		var idle int
		last, idle = g.ObserveRound(keys, fps, 0)
		if i < NoProgressFamilyRoundLimit-1 && last {
			t.Fatalf("第 %d 轮就判停滞（族级阈值 %d）", i+1, NoProgressFamilyRoundLimit)
		}
		_ = idle
	}
	if !last {
		t.Fatalf("换参数但结果恒同 ⇒ 应判停滞（族级阈值 %d），却没判", NoProgressFamilyRoundLimit)
	}
}

// 写盘仍是进展（既有语义不许退化）。
func TestProgressGateWriteStillCounts(t *testing.T) {
	g := newProgressGate()
	for i := 0; i < 3; i++ {
		g.ObserveRound([]string{"fs_write|a"}, []string{"x"}, 0)
	}
	stop, idle := g.ObserveRound([]string{"fs_write|a"}, []string{"x"}, 1)
	if stop || idle != 0 {
		t.Fatalf("写盘应清零：stop=%v idle=%d", stop, idle)
	}
}
