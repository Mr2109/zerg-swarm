package main_test

import (
	"strings"
	"testing"

	zerg "github.com/Mr2109/zerg-swarm/core/cmd/zerg"
	"github.com/Mr2109/zerg-swarm/core/internal/compress"
)

// estimate_tokens_unified_test.go —— `zerg impact` 波纹卡片的 token 尺子
// 必须与唯一真源 compress.EstimateTokens **逐例同值**（裁条目只认这一把尺子）。
//
// 设计现读口径（§4.4 逐字「字节数 ÷ 4」）不是估算器，只作对照展示：本件同时把它钉成 ceil(bytes/4)。
func TestImpactTokenEstimateDelegatesToCanonical(t *testing.T) {
	ins := []string{
		"",
		"   ",
		strings.Repeat("中文", 100),
		"中文分词",
		"what=压缩阈值 · why=契约 · how=改三处 · red=是",
		"the quick brown fox jumps over lazy dog 1234",
		"abcde",
		"测试🙂😀",
		"故障🙂复盘",
	}
	for _, in := range ins {
		cons, b4 := zerg.ImpactTokenEstimateForTest(in)
		if want := compress.EstimateTokens(in); cons != want {
			t.Errorf("影响卡保守口径(%q)=%d ≠ 真源 %d（裁条目的人不能自带另一把尺子）", in, cons, want)
		}
		if want := (len(in) + 3) / 4; b4 != want {
			t.Errorf("设计现读口径(%q)=%d ≠ 字节÷4 上取整 %d（§4.4 逐字）", in, b4, want)
		}
	}
	// 旧实现的保守口径（表意字×1 + 其余字节÷4，ASCII 上取整）与真源的差：只有 ASCII 余数非 0 处 +1。
	if cons, _ := zerg.ImpactTokenEstimateForTest("abcde"); cons != 1 {
		t.Errorf("ASCII 5 字符 = %d，期望 1（旧实现上取整为 2）", cons)
	}
	// 纯中文条目逐字不变：200 字 = 200（新旧同值）—— 说明本单不动卡片预算的语义。
	if cons, b4 := zerg.ImpactTokenEstimateForTest(strings.Repeat("中", 200)); cons != 200 || b4 != 150 {
		t.Errorf("CJK 200 字：保守 %d（期望 200）· 字节÷4 %d（期望 150）", cons, b4)
	}
}
