// compress_budget_test.go — 2026-11-07：触发线 / 目标窗口分开之后，真压路径的回归判据。
//
// 改前（实测 chat_20261107_163241_b0eefc）：
//
//	trigger = 111,845 被当成 compress.Policy.Budget
//	待压切片 ≤ compactSumMaxTokens(32,000)
//	Apply: ratio = 32,000/111,845 = 0.29 < RotPct 0.50 ⇒ mechanism=none（49 轮全是它）
//
// 改后：Policy.Budget = 可用窗口（223,690），且「该不该压」由整史用量 vs 触发线判过 ⇒
// 超阈值的那一轮必须交出 mechanism=summarize 且 after < before。
package loopcore

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// budgetTestMsgs —— n 条等长消息，每条 ≈ tokensPerMsg token（ASCII ⇒ 4 字符/token）。
//
// 每条正文必须**互不相同**：内容完全相同会被 free 剪枝的 dedupe 整段折掉，
// 那样测的就不是「摘要引擎真压」，而是「去重把夹具吃光了」（第一次写这条测试就踩到）。
func budgetTestMsgs(n, tokensPerMsg int) []map[string]any {
	out := make([]map[string]any, 0, n)
	for i := 0; i < n; i++ {
		head := fmt.Sprintf("round %03d 读取 core/internal/app/file%03d.go 成功；", i, i)
		pad := tokensPerMsg*4 - len(head)
		if pad < 0 {
			pad = 0
		}
		out = append(out, map[string]any{
			"role":    "user",
			"content": head + strings.Repeat("a", pad),
		})
	}
	return out
}

// TestCompactOverThresholdReallyCompresses —— (b) 超阈值 ⇒ 不是 none，是真压并报出 before/after。
func TestCompactOverThresholdReallyCompresses(t *testing.T) {
	msgs := budgetTestMsgs(200, 1000) // ≈ 200,000 token
	cfg := Config{
		KeepRecent:    3,
		CompactBudget: 100000, // 触发线：整史 200,000 ≥ 100,000 ⇒ 该压
		CompactWindow: 200000, // 目标窗口：Policy.Budget（发送面可用窗口）
	}
	var payload string
	d := fakeDeps(&Response{Content: "## Goal\n保留全部要点。"}, nil)
	d.Events = func(event, got string) {
		if event == "compact_result" {
			payload = got
		}
	}

	out, ok := compactMessagesViaCompress(context.Background(), cfg, "test-model", d, msgs)
	if !ok {
		t.Fatalf("超阈值却未压缩（历史原样返回）；事件=%s", payload)
	}
	if len(out) >= len(msgs) {
		t.Fatalf("压了但条数没减：原 %d 压后 %d", len(msgs), len(out))
	}
	if payload == "" {
		t.Fatalf("压缩成功却没发 compact_result 事件")
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(payload), &m); err != nil {
		t.Fatalf("事件载荷不是合法 JSON：%v（%s）", err, payload)
	}
	before := int(m["before"].(float64))
	after := int(m["after"].(float64))
	t.Logf("event=%s", payload)
	if got := m["mechanism"]; got != "summarize" {
		t.Fatalf("mechanism 应为 summarize（真压），实测 %v", got)
	}
	if after >= before || after <= 0 {
		t.Fatalf("读数不自洽：before=%d after=%d", before, after)
	}
	// 决策输入必须一起落盘，否则下次「为什么没压」仍不可解释。
	if int(m["threshold"].(float64)) != 100000 {
		t.Fatalf("threshold 应报触发线 100000，实测 %v", m["threshold"])
	}
	if int(m["budget"].(float64)) != 200000 {
		t.Fatalf("budget 应报目标窗口 200000（Policy.Budget），实测 %v", m["budget"])
	}
	if int(m["usage"].(float64)) < 100000 {
		t.Fatalf("usage 应报整史用量（≥ 阈值），实测 %v", m["usage"])
	}
	if m["reason"] != "compressed" {
		t.Fatalf("reason 应为 compressed，实测 %v", m["reason"])
	}
}

// TestCompactBelowThresholdLeavesHistoryAlone —— (c) 低于阈值 ⇒ 不压、历史逐字节不变。
func TestCompactBelowThresholdLeavesHistoryAlone(t *testing.T) {
	msgs := budgetTestMsgs(40, 10) // ≈ 400 token，远低于触发线
	cfg := Config{
		KeepRecent:    3,
		CompactBudget: 100000,
		CompactWindow: 200000,
	}
	var payload string
	d := fakeDeps(&Response{Content: "不该被调用"}, nil)
	d.Events = func(event, got string) {
		if event == "compact_result" {
			payload = got
		}
	}

	out, ok := compactMessagesViaCompress(context.Background(), cfg, "test-model", d, msgs)
	if ok {
		t.Fatalf("低于阈值却压缩了（逢轮必压）")
	}
	if len(out) != len(msgs) {
		t.Fatalf("不压时条数必须不变：%d → %d", len(msgs), len(out))
	}
	if payload == "" {
		t.Fatalf("不压也要落一条可解释的事件（result=none + reason）")
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(payload), &m); err != nil {
		t.Fatalf("事件载荷不是合法 JSON：%v（%s）", err, payload)
	}
	t.Logf("event=%s", payload)
	if m["result"] != "none" {
		t.Fatalf("result 应为 none，实测 %v", m["result"])
	}
	if m["reason"] != "below_threshold" {
		t.Fatalf("reason 应为 below_threshold（否则仍看不出为什么没压），实测 %v", m["reason"])
	}
	if int(m["threshold"].(float64)) != 100000 || int(m["budget"].(float64)) != 200000 {
		t.Fatalf("事件必须同时报出 threshold/budget，实测 threshold=%v budget=%v",
			m["threshold"], m["budget"])
	}
}

// TestCompactPolicyBudgetIsWindowNotTrigger —— 单元判据：Policy.Budget 取目标窗口，不是触发线。
func TestCompactPolicyBudgetIsWindowNotTrigger(t *testing.T) {
	cfg := Config{CompactBudget: 111845, CompactWindow: 223690}
	if got := resolveCompactBudget(cfg); got != 111845 {
		t.Fatalf("触发线解析错：%d", got)
	}
	if got := resolveCompactWindow(cfg); got != 223690 {
		t.Fatalf("目标窗口解析错：%d（Policy.Budget 必须是可用窗口）", got)
	}
	// 未给目标窗口 ⇒ 回落触发线（旧调用方行为不变）。
	if got := resolveCompactWindow(Config{CompactBudget: 111845}); got != 111845 {
		t.Fatalf("回落口径错：%d", got)
	}
}
