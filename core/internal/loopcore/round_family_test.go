// round_family_test.go — V9（T5 · 2026-12-07）：族级空转判据（同族 + **同目标** + 零写入）。
//
// 真正的打转形态（实测）：同一个文件换 offset/query 反复读，几十轮零写入。
// ✗ 不是「每轮读不同文件」——那是正当探索（W9 读 f1..f12、无文本闸 25 轮读代码都因此被误杀过一次）。
//
// 负控（父代）：把 NoProgressFamilyRoundLimit 变异成 999 ⇒ 第 1 段必红。
package loopcore

import "testing"

func TestProgressGateFamilyIdleTriggers(t *testing.T) {
	p := newProgressGate()
	// 同一目标（同一文件）四轮，参数各不同，均无写入 ⇒ 第 4 轮必响。
	rounds := []string{
		`fs_read|{"path":"round_budget.go","offset":1}`,
		`fs_read|{"path":"round_budget.go","offset":40}`,
		`fs_read|{"path":"round_budget.go","offset":80}`,
		`fs_read|{"path":"round_budget.go","query":"keys"}`,
	}
	for i, key := range rounds {
		stalled, _ := p.ObserveRound([]string{key}, nil, 0)
		// ✗ 不用常量作期望值 —— 那是自指测试（常量被改坏期望跟着坏，负控永远不红）。
		wantStalled := i+1 >= 4
		if stalled != wantStalled {
			t.Fatalf("第 %d 轮：stalled 期望 %v，实得 %v（familyIdle=%d）",
				i+1, wantStalled, stalled, p.familyIdle)
		}
	}

	// 写成功一次 ⇒ 两个计数都清零（写盘是进展）。
	if stalled, _ := p.ObserveRound([]string{`fs_write|{"path":"c.go"}`}, nil, 1); stalled {
		t.Fatalf("写入成功后不该判停滞")
	}
	if p.familyIdle != 0 {
		t.Fatalf("写入成功后 familyIdle 应清零，实得 %d", p.familyIdle)
	}

	// 换目标 ⇒ 族计数重开（同一工具读别的文件 = 新事）。
	p2 := newProgressGate()
	for i := 0; i < 3; i++ {
		key := `fs_read|{"path":"a.go","offset":` + string(rune('1'+i)) + `}`
		if s, _ := p2.ObserveRound([]string{key}, nil, 0); s {
			t.Fatalf("第 %d 轮不该停滞", i+1)
		}
	}
	if s, _ := p2.ObserveRound([]string{`fs_read|{"path":"b.go"}`}, nil, 0); s {
		t.Fatalf("换目标后不该立即判停滞（族计数应重开）")
	}
}

// ★ 回归位：每轮读**不同文件**是正当探索，族级判据不许响（W9 / 25 轮读代码误杀就是这么来的）。
func TestProgressGateFamilyIdleIgnoresDifferentTargets(t *testing.T) {
	p := newProgressGate()
	for i := 0; i < 8; i++ {
		key := `read|{"path":"f` + string(rune('0'+i)) + `.txt"}`
		if stalled, _ := p.ObserveRound([]string{key}, nil, 0); stalled {
			t.Fatalf("第 %d 轮读了新文件却判空转（误杀正当探索）", i+1)
		}
	}
}

// 参数里没有目标（path/file/target/cmd）⇒ 交给轮级 idle，族级不判。
func TestProgressGateFamilyIdleNeedsTarget(t *testing.T) {
	p := newProgressGate()
	for i := 0; i < 6; i++ {
		key := `noText|{"q":"` + string(rune('a'+i)) + `"}`
		if stalled, _ := p.ObserveRound([]string{key}, nil, 0); stalled {
			t.Fatalf("无目标参数时不该按族级判停滞（第 %d 轮）", i+1)
		}
	}
}
