package loopcore

import (
	"context"
	"strings"
	"testing"
)

// 集成判据（GAP-20261124-04）：**引擎摘要这条线真的接通**。
//
// 单测（compress 包）只证明 SummaryEngine 会压；这一条证明 loopcore 的装配是通的：
// cfg.LastPromptTokens 撞线 ⇒ 走 summary 引擎 ⇒ 真调用 Infer ⇒ 产物变小。
// 现场反例：真机上 109867 token 的会话空转到底（segs=1 + 摘要器没被调度），
// 这条判据就是防那种"看起来接了、实际没调"的形态。
func TestCompactMessagesUsesEngineSummarizer(t *testing.T) {
	t.Setenv("ZERG_CHAT_COMPACT", "")  // 新路径
	t.Setenv("ZERG_COMPRESSOR_ON", "") // 不依赖 ONNX

	big := strings.Repeat("这是一段历史工具回执，内容冗长但结论已在后续消息里。", 120) // 每条约 3.8k 字
	msgs := []map[string]any{}
	for i := 0; i < 20; i++ {
		msgs = append(msgs, map[string]any{"role": "assistant", "content": "第 " + string(rune('A'+i)) + " 步已完成，结论：见文件:行。"})
		msgs = append(msgs, map[string]any{"role": "tool", "content": big})
	}
	before := compactUsageTokens(msgs)

	calls := 0
	infer := func(ctx context.Context, model, sys string, in []map[string]any, onDelta func(string, string), tools []map[string]any) (*Response, error) {
		calls++
		return &Response{Content: "【上下文摘要】早期工具回执已归并；关键结论与文件:行 保留在后续消息。"}, nil
	}

	cfg := Config{
		CompactBudget:    20000,  // 触发线（远低于本夹具用量）
		CompactWindow:    60000,  // 目标窗口（>0 ⇒ 选 summary 引擎）
		LastPromptTokens: 150000, // 引擎真值：这一轮 prompt 已 15 万
		KeepRecent:       3,
	}
	out, ok := compactMessagesViaCompress(context.Background(), cfg, "example-35b-v2", Deps{Infer: infer}, msgs)
	if !ok {
		t.Fatalf("压缩该发生却没发生（before=%d）", before)
	}
	if calls == 0 {
		t.Fatal("摘要器一次都没被调用 —— 引擎摘要线没接通（这正是本缺口的核心症状）")
	}
	after := compactUsageTokens(out)
	if after >= before {
		t.Fatalf("压完没变小：%d → %d", before, after)
	}
	if len(out) == 0 {
		t.Fatal("压完不许为空（历史不能整段消失）")
	}
	// 结论消息必须还在（不许只留摘要）
	keep := false
	for _, m := range out {
		if strings.Contains(bridgeContentText(m["content"]), "文件:行") {
			keep = true
			break
		}
	}
	if !keep {
		t.Fatal("含「文件:行」的结论消息被压没了 —— 结论必须逐字保留")
	}
}

// TestCompactDoneHookFiresOnSuccess —— 压缩成功必须回调 OnCompactDone（会话侧据此落 compact-log 一行）。
//
// 病态（2026-11-25 真机）：loopcore 路径压成功了（reason=compressed，31,194→10,067），
// 但 compact_snapshots 仍是 0 行 ⇒ "有没有压过"不可查。本判据钉住回调。
func TestCompactDoneHookFiresOnSuccess(t *testing.T) {
	t.Setenv("ZERG_CHAT_COMPACT", "")
	t.Setenv("ZERG_COMPRESSOR_ON", "")

	big := strings.Repeat("这是一段历史工具回执，内容冗长但结论已在后续消息里。", 120)
	msgs := []map[string]any{}
	for i := 0; i < 20; i++ {
		msgs = append(msgs, map[string]any{"role": "assistant", "content": "第 " + string(rune('A'+i)) + " 步已完成。"})
		msgs = append(msgs, map[string]any{"role": "tool", "content": big})
	}
	infer := func(ctx context.Context, model, sys string, in []map[string]any, onDelta func(string, string), tools []map[string]any) (*Response, error) {
		return &Response{Content: "【上下文摘要】早期工具回执已归并。"}, nil
	}
	got := 0
	var before, after int
	var mech string
	d := Deps{Infer: infer, OnCompactDone: func(b, a int, m string) { got++; before, after, mech = b, a, m }}

	cfg := Config{CompactBudget: 20000, CompactWindow: 60000, LastPromptTokens: 150000, KeepRecent: 3}
	_, ok := compactMessagesViaCompress(context.Background(), cfg, "example-35b-v2", d, msgs)
	if !ok {
		t.Fatal("夹具应压成功")
	}
	if got != 1 {
		t.Fatalf("压缩成功应回调 1 次 OnCompactDone，实际 %d 次", got)
	}
	if before <= after {
		t.Fatalf("回调读数应体现压缩（before=%d after=%d）", before, after)
	}
	if mech == "" {
		t.Fatal("回调应带机制名（summarize/prune…）")
	}
}
