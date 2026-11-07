// chat_compact_budget_test.go — 2026-11-07 自动压缩「恒 result=none」的回归判据。
//
// 病状（实测，chat_20261107_163241_b0eefc）：197 条 / 161,022 token，`--dry-run` 说可压
// （可压到 24 条 / 38,234 token），运行期 compact 事件 49 条全是 result=none、tokens_in 恒 19,027。
//
// 真因不是「Budget 为 0」，而是**两个量被当成一个**：
//
//	· 触发线 threshold = 可用窗口 × 0.5（本机 example-35b-v2：111,845）
//	· 目标窗口 budget  = 可用窗口本身（本机 example-35b-v2：223,690）
//
// 调用方把 threshold 传成了 compress.Policy.Budget ⇒ 比例闸以 111,845 为分母，
// 而待压切片被 compactSumMaxTokens(32,000) 硬封顶 ⇒ 32K/111,845 = 0.29 < RotPct 0.5，恒不撞线。
//
// 本文件锁三件事（对应用户要求 a/b/c）：
//
//	a. 可用窗口 / 阈值**同一条算式**算出来且都 > 0（阈值 < 可用窗口）；
//	b. 超阈值 ⇒ 计划面判「可压」（不是 none）；
//	c. 低于阈值 ⇒ 仍不压（防「逢轮必压」）。
package chat

import (
	"strings"
	"testing"
)

// compactBudgetTestModel —— 有 256K 窗口的模型（与病状会话同族），让阈值/预算落在实数区间。
const compactBudgetTestModel = "example-35b-v2"

// testPrompt —— 一段 8,000 字符的 ASCII 提示（≈2,000 token），只用来让 system 开销非零。
func testPrompt() string { return strings.Repeat("system rule ", 727) }

// (a) 预算与阈值都由 compactThresholdReadout 算出、都 > 0，且阈值是可用窗口的比例。
func TestCompactBudgetPositiveAndSameFormula(t *testing.T) {
	r := compactThresholdReadout(compactBudgetTestModel, testPrompt(), "")
	t.Logf("ctx=%d system=%d tools=%d out=%d margin=%d avail=%d ratio=%g threshold=%d",
		r.Ctx, r.System, r.Tools, r.Out, r.Margin, r.Avail, r.Ratio, r.Threshold)

	if r.Ctx <= 0 {
		t.Fatalf("ctx 未标定：%d（模型 %s 应有注册表/档案/环境真值）", r.Ctx, compactBudgetTestModel)
	}
	if r.Avail <= 0 {
		t.Fatalf("可用窗口（= Policy.Budget 的真源）为 %d，必须 > 0", r.Avail)
	}
	if r.Threshold <= 0 {
		t.Fatalf("触发线为 %d，必须 > 0", r.Threshold)
	}
	if r.Floored {
		t.Fatalf("可用窗口触底（floor 生效）⇒ 本夹具不适用：avail=%d", r.Avail)
	}
	// 发送面同一公式：可用 = ctx − system − tools − 输出预留 − 安全余量。
	if want := r.Ctx - r.System - r.Tools - r.Out - r.Margin; r.Avail != want {
		t.Fatalf("可用窗口不是发送面公式：got %d want %d", r.Avail, want)
	}
	// 触发线 = 可用窗口 × 比例；目标窗口 = 可用窗口 ⇒ 两者必须分开且阈值更小。
	if want := int(float64(r.Avail) * r.Ratio); r.Threshold != want {
		t.Fatalf("触发线不是 avail×ratio：got %d want %d", r.Threshold, want)
	}
	if r.Threshold >= r.Avail {
		t.Fatalf("触发线 %d 不该 ≥ 可用窗口 %d（两者被混成一个量的典型症状）", r.Threshold, r.Avail)
	}
}

// (b) 200 条消息、整史用量超阈值 ⇒ 计划面判「可压」（Compressible=true，且给出释放量）。
func TestCompactPlanOverThresholdIsCompressible(t *testing.T) {
	sys := testPrompt()
	trigger := CompactTriggerTokensWithOverhead(compactBudgetTestModel, sys, "")
	if trigger <= 0 {
		t.Fatalf("阈值必须 > 0，实测 %d", trigger)
	}
	msgs := overThresholdMessages(trigger, 200)
	plan := PlanCompact(msgs, compactBudgetTestModel, sys, "")

	t.Logf("msgs=%d before=%d after=%d freed=%d compressible=%v reason=%s",
		plan.MessagesBefore, plan.TokensBefore, plan.TokensAfter,
		plan.TokensFreed, plan.Compressible, plan.Reason)

	if plan.TokensBefore <= trigger {
		t.Fatalf("夹具没造好：用量 %d 未超阈值 %d", plan.TokensBefore, trigger)
	}
	if !plan.Compressible {
		t.Fatalf("超阈值却判不可压：reason=%q", plan.Reason)
	}
	if plan.Reason != "可压" {
		t.Fatalf("超阈值时 reason 应为「可压」，实测 %q", plan.Reason)
	}
	if plan.TokensFreed <= 0 || plan.TokensAfter >= plan.TokensBefore {
		t.Fatalf("可压却没有释放量：before=%d after=%d freed=%d",
			plan.TokensBefore, plan.TokensAfter, plan.TokensFreed)
	}
}

// (c) 低于阈值 ⇒ 不压（防「逢轮必压」）。
func TestCompactPlanBelowThresholdStaysUntouched(t *testing.T) {
	sys := testPrompt()
	msgs := shortMessages(8, 40)
	plan := PlanCompact(msgs, compactBudgetTestModel, sys, "")

	t.Logf("msgs=%d before=%d compressible=%v reason=%s",
		plan.MessagesBefore, plan.TokensBefore, plan.Compressible, plan.Reason)

	if plan.Compressible {
		t.Fatalf("低于阈值却判可压（会逢轮必压）：%+v", plan)
	}
	if plan.TokensFreed != 0 || plan.TokensAfter != plan.TokensBefore {
		t.Fatalf("不压时读数必须不动：before=%d after=%d freed=%d",
			plan.TokensBefore, plan.TokensAfter, plan.TokensFreed)
	}
	if !strings.Contains(plan.Reason, "未达压缩阈值") {
		t.Fatalf("不压的 reason 应说明「未达阈值」，实测 %q", plan.Reason)
	}
}

// overThresholdMessages —— n 条消息，整史估算 ≈ trigger×1.2（每条等长，ASCII ⇒ 4 字符/token）。
func overThresholdMessages(trigger int, n int) []*Message {
	perMsgTokens := (trigger*12/10)/n + 1 // 1.2×trigger 摊到 n 条
	if perMsgTokens < 1 {
		perMsgTokens = 1
	}
	out := make([]*Message, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, &Message{
			ID:      int64(i + 1),
			Role:    "user",
			Content: strings.Repeat("a", perMsgTokens*4),
			Active:  true,
		})
	}
	return out
}

// shortMessages —— n 条短消息（每条 ≈ chars/4 token），用来造「远低于阈值」的对照。
func shortMessages(n, chars int) []*Message {
	out := make([]*Message, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, &Message{
			ID:      int64(i + 1),
			Role:    "user",
			Content: strings.Repeat("b", chars),
			Active:  true,
		})
	}
	return out
}
