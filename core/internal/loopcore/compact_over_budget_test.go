package loopcore

import "testing"

// 判据（GAP-20261123-05）：压缩终态只认「用量仍超预算」。
//
// 实测病态：一轮 fs_read 读进 15 KB 稿 ⇒ shouldCompact 被「单条长回执」闸命中恒 true，
// 而压缩器按用量判 below_threshold ⇒ 空转两次即 compression_exhausted（上下文才用 3.6%）。
func TestCompactOverBudgetIgnoresTriggerGates(t *testing.T) {
	cfg := Config{ContextWindow: 262144, FixedOverhead: 42470}
	// 9.3k 用量：远低于预算（≈219674 × 0.9）
	msgs := []map[string]any{
		{"role": "user", "content": "审一下这份稿"},
		{"role": "tool", "content": repeatRunes('x', 15000)}, // 单条长回执：触发闸会命中
	}
	if compactOverBudget(msgs, cfg) {
		t.Fatalf("用量远低于预算却被判「仍超」⇒ 会把正常会话判成 compression_exhausted")
	}
	// 真超预算（模拟 30 万 token）：必须判超
	big := []map[string]any{{"role": "tool", "content": repeatRunes('y', 1200000)}}
	if !compactOverBudget(big, cfg) {
		t.Fatalf("用量远超预算却判「没超」⇒ 压缩永不触发，会把窗口打穿")
	}
}

// TestCompactOverBudgetUsesLastPromptTokens —— 判定必须用引擎真值（含 system + 工具 schema + 历史）。
//
// 2026-11-25 实测：sessions.last_prompt_tokens 长期为 0 ⇒ 回落"只估历史"；
// 同一轮引擎 138,919 / 本地估历史 74,587 ⇒ 每轮少算 6.4 万 ⇒ 阈值 10.9 万时真实已 13.9 万
// 却连续 12 次 below_threshold，压缩永不触发。
func TestCompactOverBudgetUsesLastPromptTokens(t *testing.T) {
	msgs := []map[string]any{
		{"role": "user", "content": "hi"},
		{"role": "assistant", "content": "ok"},
	}
	cfg := Config{CompactBudget: 1000}

	cfg.LastPromptTokens = 500 // 引擎说 500 ⇒ 未超
	if compactOverBudget(msgs, cfg) {
		t.Fatal("500 < 预算 1000 ⇒ 不该判超")
	}
	cfg.LastPromptTokens = 2000 // 引擎说 2000 ⇒ 超（历史本身很小，靠真值才判得出）
	if !compactOverBudget(msgs, cfg) {
		t.Fatal("引擎真值 2000 ≥ 预算 1000 ⇒ 必须判超")
	}
	cfg.LastPromptTokens = 0 // 无真值 ⇒ 回落估算，小历史不该超
	if compactOverBudget(msgs, cfg) {
		t.Fatal("无真值时按估算判，小历史不该超")
	}
}

func repeatRunes(r rune, n int) string {
	b := make([]rune, n)
	for i := range b {
		b[i] = r
	}
	return string(b)
}
