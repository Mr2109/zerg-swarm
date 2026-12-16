package chat

import (
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/compress"
)

// estimate_tokens_unified_test.go —— chat 面（压缩阈值 / 观测 / 固定开销共用的 estimateTokens）
// 必须与唯一真源 compress.EstimateTokens **逐例同值**。✗ 两套算法。
func TestChatEstimateTokensDelegatesToCanonical(t *testing.T) {
	ins := []string{
		"",
		"   ",
		strings.Repeat("中文", 100),
		strings.Repeat("中", 200),
		"中文分词",
		"压缩阈值与上下文预算：token estimation drift 同一段中文在不同地方算出的数不同，压缩阈值跟着飘。",
		"the quick brown fox jumps over lazy dog 1234",
		"abcde",
		"测试🙂😀",
		"故障🙂复盘",
		"\t\n\r ",
	}
	for _, in := range ins {
		if got, want := estimateTokens(in), compress.EstimateTokens(in); got != want {
			t.Errorf("chat.estimateTokens(%q)=%d ≠ compress.EstimateTokens=%d（不同源）", in, got, want)
		}
	}
	// 旧口径（中文 0.7 字/token ⇒ 1.43 token/字）在 200 字上是 285 ⇒ 统一后 200（差 85 · -30%）。
	// 阈值算式（ctx − 固定开销）× 比例**一个字未动**；读数变化全部来自「尺子同一把」。
	if got := estimateTokens(strings.Repeat("中", 200)); got != 200 {
		t.Errorf("CJK 200 字 = %d，期望 200（真源 1 token/字；旧 0.7 字/token 口径为 285）", got)
	}
	// 旧口径把非汉字的非 ASCII 当 ASCII ⇒ emoji 被漏算；统一后逐 rune 计 1。
	if got := estimateTokens("测试🙂😀"); got != 4 {
		t.Errorf("emoji 混排 = %d，期望 4（旧口径 2 —— 把 emoji 算成 ASCII 的缺陷）", got)
	}
}
