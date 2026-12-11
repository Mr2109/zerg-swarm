package chat

import (
	"strings"
	"testing"
)

// bigMsg —— 造一条约 tokens 量级的消息（中文按 1 字≈1 token 估算）。
func bigMsg(id int64, tokens int) *Message {
	return &Message{ID: id, Role: "user", Content: strings.Repeat("填", tokens)}
}

// TestCompactTailTokensClamp —— 尾段预算 = clamp(ctx×2.5%, 10k, 25k) 且 ≤ ctx/2。
func TestCompactTailTokensClamp(t *testing.T) {
	cases := []struct {
		ctx  string
		want int
	}{
		{"262144", 10_000},  // 6553 → 抬到下限 10k
		{"1024000", 25_000}, // 25600 → 压到上限 25k
		{"8192", 4096},      // 下限 10k 超过 ctx/2 ⇒ 取 ctx/2
	}
	for _, c := range cases {
		t.Setenv("ZERG_CHAT_CTX_TOKENS", c.ctx)
		if got := CompactTailTokens("any-model"); got != c.want {
			t.Errorf("ctx=%s ⇒ tail=%d，应 %d", c.ctx, got, c.want)
		}
	}
	t.Setenv("ZERG_CHAT_CTX_TOKENS", "")
	// ★ 取不到 ctx ⇒ 回落**下限 10k**（不是 0）：回 0 会掉回「尾 20 条」，
	//   长会话里等于保护 14 万 token（实测 J1 只释放 53432/197813）。
	if got := CompactTailTokens(""); got != 10_000 {
		t.Errorf("取不到 ctx 应回落下限 10k，实得 %d", got)
	}
}

// TestCompactMiddleSegmentByTokens —— 核心判据：21 条 × 1 万 token 的会话，
// 按条数口径必然「无可压中段」（3+20=23 > 21），按 token 口径必须压得动。
func TestCompactMiddleSegmentByTokens(t *testing.T) {
	msgs := make([]*Message, 0, 21)
	for i := 0; i < 21; i++ {
		msgs = append(msgs, bigMsg(int64(i+1), 10_000))
	}
	if src, _ := compactMiddleSegment(msgs, 0); len(src) != 0 {
		t.Fatalf("条数口径应判「没得压」（3+20>21），实得 %d 条", len(src))
	}
	src, ids := compactMiddleSegment(msgs, 10_000)
	if len(src) == 0 || len(ids) == 0 {
		t.Fatal("token 口径必须压得动（否则 19 万 token 会话永远 wasted）")
	}
	if len(src) != len(ids) {
		t.Fatalf("src 与 ids 长度不一致：%d vs %d", len(src), len(ids))
	}
	// ★ 首段也按 token：每条 1 万、首段预算 1 万 ⇒ 只留首条（start=1）；尾段预算 1 万 ⇒ 留 1 条。
	//   中段 = 21 - 1 - 1 = 19 条。
	if len(src) != 19 {
		t.Fatalf("中段应 19 条（首 1 + 尾 1 保留），实得 %d", len(src))
	}
	// 最后一条绝不能被压（最近一轮原文必须在）。
	for _, m := range src {
		if m.ID == 21 {
			t.Fatal("最后一条被划进中段（最近一轮必须保留）")
		}
	}
}

// TestCompactMessagesWithTailKeepsShortBigSession —— 导出件同样要能压「少而大」的会话。
func TestCompactMessagesWithTailKeepsShortBigSession(t *testing.T) {
	msgs := make([]Message, 0, 21)
	for i := 0; i < 21; i++ {
		msgs = append(msgs, *bigMsg(int64(i+1), 10_000))
	}
	if src, _ := CompactMessagesWithTail(msgs, 0); len(src) != 0 {
		t.Fatalf("旧口径应无可压，实得 %d", len(src))
	}
	src, ids := CompactMessagesWithTail(msgs, 10_000)
	if len(src) == 0 {
		t.Fatal("token 口径应能压")
	}
	for _, id := range ids {
		if id == 21 {
			t.Fatal("最后一条被压（违反「尾段至少留一条」）")
		}
	}
}
