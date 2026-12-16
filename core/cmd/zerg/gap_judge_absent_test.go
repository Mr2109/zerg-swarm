package main

import "testing"

// TestGapJudgeOneVerifyAbsent —— 反向判据（`--verify-absent`，缺件类缺口）在**验账**时也要认。
//
// 病根（2026-11-25 实测）：`gap add` 认这个旗标（反向校验：命令必须解析不到才收下），
// 而 `gapJudgeOne` 不读它 —— 只按「真跑 rc==0 ⇒ 已解」一条规则判 ⇒ 这类账必然早退成
// 「判据不可跑」，于是**能立不能销**。
//
// 口径（语义反转）：
//
//	· 判据**仍解析不到**（命令还不存在）= 缺口还在，保持原状态、不算错
//	· 判据**解析得到**（命令已存在）= 已解
//	· 人拍板 `不做` ⇒ 无论如何不许翻状态
func TestGapJudgeOneVerifyAbsent(t *testing.T) {
	// ① 命令不存在（用一条绝不会在命令树里的路径）⇒ 仍缺、但**不是错**
	led := gapLedger{Recs: []gapRecord{{
		ID: "GAP-TEST-01", State: gapStOpen,
		VerifyCmd: "zerg zz-not-a-command-zz", VerifyAbsent: true,
	}}}
	v := gapJudgeOne(led, 0)
	if v.Err != "" {
		t.Fatalf("反向判据解析不到**是预期读数**，不该报「判据不可跑」：%s", v.Err)
	}
	if v.After != gapStOpen {
		t.Fatalf("命令仍不存在 ⇒ 状态应保持「仍缺」，实际 %q", v.After)
	}
	if v.JudgeRC != 2 {
		t.Fatalf("应记 rc=2（未知命令）作读数，实际 %d", v.JudgeRC)
	}

	// ② 命令已存在（用一条真在树里的命令）⇒ 已解
	led.Recs[0].VerifyCmd = "zerg gap ls"
	v = gapJudgeOne(led, 0)
	if v.Err != "" {
		t.Fatalf("不该报错：%s", v.Err)
	}
	if v.After != gapStSolved {
		t.Fatalf("命令已存在 ⇒ 应判「已解」，实际 %q", v.After)
	}

	// ③ 拍板「不做」⇒ 判据不许翻状态
	led.Recs[0].State = gapStWontDo
	v = gapJudgeOne(led, 0)
	if v.After != gapStWontDo {
		t.Fatalf("不做档不许被判据翻状态，实际 %q", v.After)
	}
}
