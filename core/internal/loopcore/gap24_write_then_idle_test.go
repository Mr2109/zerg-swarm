package loopcore

import (
	"fmt"
	"testing"
)

// gap24_write_then_idle_test.go —— GAP-20261210-24 判据（2026-12-10 父代实做）
//
// 病：交付件写完落盘后，旅程继续只读勘察 ⇒ D2 的"新指纹=进展"让 idle 永远清零 ⇒
// 只能空转到 max rounds（实测 DA2：件 14:08:21 落盘，14:17 仍在第 13 轮，1738s/19 轮）。
// 治法：已交付后只有"再次写盘"才算进展；连续 2 轮只读 ⇒ 判停滞。

// ① 已写盘后连续 2 轮只读（即使每轮都是新指纹）⇒ 判停滞
func TestGap24_WriteThenIdleStalls(t *testing.T) {
	g := newProgressGate()
	if st, _ := g.ObserveRound([]string{"zerg|{}"}, []string{"fp1"}, 1); st {
		t.Fatalf("写盘轮不该判停滞")
	}
	if st, _ := g.ObserveRound([]string{"zerg|{}"}, []string{"fp2"}, 0); st {
		t.Fatalf("已交付后第 1 轮只读不该立刻判（给一轮缓冲）")
	}
	if st, _ := g.ObserveRound([]string{"zerg|{}"}, []string{"fp3"}, 0); !st {
		t.Fatalf("已交付后连续 2 轮只读必须判停滞（GAP-24）")
	}
}

// ② 从未写盘 ⇒ 仍按原阈值（6 轮），只读勘察不许被提前砍（防误伤 D2 的正当探索）
func TestGap24_NoWriteKeepsOldLimit(t *testing.T) {
	g := newProgressGate()
	for i := 0; i < 5; i++ {
		k := []string{fmt.Sprintf("zerg|{\"command\":\"read-%d\"}", i)}
		fp := []string{fmt.Sprintf("fp-%d", i)}
		if st, _ := g.ObserveRound(k, fp, 0); st {
			t.Fatalf("从未写盘的第 %d 轮不该判停滞（阈值仍为 %d）", i+1, NoProgressRoundLimit)
		}
	}
}

// ③ 已交付后再次写盘 ⇒ 清零，重新给一轮缓冲
func TestGap24_RewriteClearsIdle(t *testing.T) {
	g := newProgressGate()
	g.ObserveRound([]string{"zerg|{}"}, []string{"fp1"}, 1)
	g.ObserveRound([]string{"zerg|{}"}, []string{"fp2"}, 0)
	if st, _ := g.ObserveRound([]string{"zerg|{}"}, []string{"fp3"}, 1); st {
		t.Fatalf("再次写盘应清零空转计数")
	}
	if st, _ := g.ObserveRound([]string{"zerg|{}"}, []string{"fp4"}, 0); st {
		t.Fatalf("写盘后第 1 轮只读不该判（缓冲一轮）")
	}
}
