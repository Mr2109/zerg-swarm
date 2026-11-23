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

func repeatRunes(r rune, n int) string {
	b := make([]rune, n)
	for i := range b {
		b[i] = r
	}
	return string(b)
}
