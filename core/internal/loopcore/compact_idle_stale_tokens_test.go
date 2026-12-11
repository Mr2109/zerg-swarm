package loopcore

// 2026-12-08 假死回归：空转一次后，引擎旧数不得把会话判死。
//
// 现场：lane 会话 before=7592 token（预算 218636），引擎上一轮自报大数 ⇒ 终态判据读旧数判"超"
// ⇒ 连压 2 次 ⇒ compression_exhausted，上下文只用了 3%。
// 两态：① 估算在预算内 ⇒ 旧数作废（0）② 估算真超 ⇒ 旧数保留（不许掩盖真溢出）。

import "testing"

func TestIdleCompactInvalidatesStaleEngineTokens(t *testing.T) {
	msgs := []map[string]any{
		{"role": "user", "content": "短题面"},
		{"role": "assistant", "content": "短回答"},
	}
	cfg := Config{ContextWindow: 262144, LastPromptTokens: 786938}
	got := compactUsageAfterIdle(cfg, msgs)
	if got != 0 {
		t.Fatalf("估算 %d 远小于预算，引擎旧数 %d 应作废 ⇒ 得 %d", compactUsageTokens(msgs), cfg.LastPromptTokens, got)
	}
	// 作废之后终态判据必须说"不超"（否则照样判死）
	cfg.LastPromptTokens = got
	if compactOverBudget(msgs, cfg) {
		t.Fatalf("作废旧数后仍被判超预算（budget=%d）", resolveCompactBudget(cfg))
	}
}

func TestIdleCompactKeepsEngineTokensWhenReallyOver(t *testing.T) {
	big := make([]map[string]any, 0, 8)
	long := make([]byte, 400000)
	for i := range long {
		long[i] = 'x'
	}
	for i := 0; i < 8; i++ {
		big = append(big, map[string]any{"role": "assistant", "content": string(long)})
	}
	cfg := Config{ContextWindow: 262144, LastPromptTokens: 786938}
	if got := compactUsageAfterIdle(cfg, big); got != cfg.LastPromptTokens {
		t.Fatalf("估算仍超预算时应保留引擎旧数 %d ⇒ 得 %d", cfg.LastPromptTokens, got)
	}
	if !compactOverBudget(big, cfg) {
		t.Fatalf("真溢出必须仍判超（budget=%d estimate=%d）", resolveCompactBudget(cfg), compactUsageTokens(big))
	}
}
