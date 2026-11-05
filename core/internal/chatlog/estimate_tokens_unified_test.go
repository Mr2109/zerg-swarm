package chatlog

import (
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/compress"
)

// estimate_tokens_unified_test.go —— chatlog 面（B1/B2 触发阈值与陈旧块清理的读数）
// 必须与唯一真源 compress.EstimateTokens **逐例同值**。
func TestChatlogEstimateTokensDelegatesToCanonical(t *testing.T) {
	ins := []string{
		"",
		"   ",
		strings.Repeat("中文", 100),
		"中文分词",
		"压缩阈值与上下文预算：token estimation drift 同一段中文在不同地方算出的数不同，压缩阈值跟着飘。",
		"the quick brown fox jumps over lazy dog 1234",
		"abcde",
		"测试🙂😀",
		"故障🙂复盘",
		"\t\n\r ",
		"\u3000\u3000",
	}
	for _, in := range ins {
		if got, want := EstimateTokens(in), compress.EstimateTokens(in); got != want {
			t.Errorf("chatlog.EstimateTokens(%q)=%d ≠ compress.EstimateTokens=%d（不同源）", in, got, want)
		}
	}
	// 与旧实现（ASCII 上取整）的可分辨差：5 个 ASCII 字符旧 2、新 1；中文逐字不变。
	if got := EstimateTokens("abcde"); got != 1 {
		t.Errorf("ASCII 5 字符 = %d，期望 1（旧实现上取整为 2）", got)
	}
	if got := EstimateTokens(strings.Repeat("中", 200)); got != 200 {
		t.Errorf("CJK 200 字 = %d，期望 200（与旧实现逐字一致）", got)
	}
}
