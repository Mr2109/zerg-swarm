package loopcore

import (
	"strings"
	"testing"
)

// 判据（GAP-20261124-04）：触发/终态判定必须优先用**引擎回的 prompt_tokens**。
// 现场：同一会话估算 226663、压缩器量到 104625、阈值 109589 ⇒ 估算口径下永远 below_threshold，
// 空转到底后 compression_exhausted，285KB 会话报废。
func TestCompactUsagePrefersEnginePromptTokens(t *testing.T) {
	msgs := []map[string]any{
		{"role": "user", "content": strings.Repeat("字", 100)},
		{"role": "assistant", "content": "好"},
	}
	cfg := Config{CompactBudget: 109589}

	// 估算很小（远低于阈值）⇒ 不触发
	if shouldCompact(msgs, cfg) {
		t.Fatal("估算口径下这组消息不该触发压缩")
	}

	// 引擎说这一轮 prompt 已 226663 ⇒ 必须触发（真值优先）
	cfg.LastPromptTokens = 226663
	if !shouldCompact(msgs, cfg) {
		t.Fatal("引擎真值 226663 ≥ 阈值 109589，必须触发压缩（否则就是空转）")
	}
	if !compactOverBudget(msgs, cfg) {
		t.Fatal("终态判据同样必须认引擎真值")
	}
}

// 判据：降级裁剪只动「旧的」工具回执，保留最近 keepLast 条 + 全部 user/assistant；且幂等。
func TestHardPruneToolResults(t *testing.T) {
	long := strings.Repeat("数", 5000)
	msgs := []map[string]any{
		{"role": "user", "content": "开工"},
		{"role": "tool", "content": long}, // 旧，应被裁
		{"role": "assistant", "content": "结论：文件:行 42"},
		{"role": "tool", "content": long}, // 旧，应被裁
		{"role": "tool", "content": long}, // 最近 1 条 ⇒ 保留
	}
	out := hardPruneToolResults(msgs, 1)

	if c := bridgeContentText(out[0]["content"]); c != "开工" {
		t.Fatalf("user 消息不许动，实得 %q", c)
	}
	if c := bridgeContentText(out[2]["content"]); !strings.Contains(c, "结论") {
		t.Fatalf("assistant 结论不许动，实得 %q", c)
	}
	for _, i := range []int{1, 3} {
		if c := bridgeContentText(out[i]["content"]); !strings.HasPrefix(c, "[已裁剪]") {
			t.Fatalf("第 %d 条旧工具回执应被裁剪，实得 %q", i, c)
		}
	}
	if c := bridgeContentText(out[4]["content"]); strings.HasPrefix(c, "[已裁剪]") {
		t.Fatal("最近 1 条工具回执必须保留")
	}

	// 幂等：再裁一次，已裁剪的不重复改
	again := hardPruneToolResults(out, 1)
	if c := bridgeContentText(again[1]["content"]); !strings.HasPrefix(c, "[已裁剪]") {
		t.Fatalf("二次裁剪不该改动已裁条目，实得 %q", c)
	}
}

// 判据：降级裁剪**默认关闭**（主线在测压缩，压不动就该报错暴露病因）。
func TestCompactDegradeDefaultOff(t *testing.T) {
	t.Setenv("ZERG_COMPACT_DEGRADE", "")
	if compactDegradeEnabled() {
		t.Fatal("未设开关时必须默认关闭（否则病因被自动裁剪盖住）")
	}
	t.Setenv("ZERG_COMPACT_DEGRADE", "on")
	if !compactDegradeEnabled() {
		t.Fatal("ZERG_COMPACT_DEGRADE=on 时应开启")
	}
	t.Setenv("ZERG_COMPACT_DEGRADE", "1")
	if !compactDegradeEnabled() {
		t.Fatal("=1 也应开启")
	}
}
