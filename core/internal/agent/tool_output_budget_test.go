// tool_output_budget_test.go —— 工具输出上限的口径判据（Mr2109 2026-11-26：最大上下文的 15%）。
package agent

import (
	"strings"
	"testing"
)

func envOf(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestComputeToolOutputMax(t *testing.T) {
	// ① 缺省：262144 上下文 × 15% × 4 = 157286 ⇒ 夹到 ceiling 150000
	if got := computeToolOutputMax(envOf(nil)); got != toolOutputCeiling {
		t.Fatalf("缺省应夹到 %d，实得 %d", toolOutputCeiling, got)
	}
	// ② 小上下文：16k token ⇒ 16k*0.15*4=9600 < floor ⇒ 落 floor 16000（不比旧行为更差）
	if got := computeToolOutputMax(envOf(map[string]string{"ZERG_MODEL_CONTEXT_TOKENS": "16384"})); got != toolOutputFloor {
		t.Fatalf("小上下文应落 floor %d，实得 %d", toolOutputFloor, got)
	}
	// ③ 中间档：65536 token ⇒ 39321 字符（floor< x <ceiling，不夹）
	if got := computeToolOutputMax(envOf(map[string]string{"ZERG_MODEL_CONTEXT_TOKENS": "65536"})); got != 39321 {
		t.Fatalf("65536 上下文应得 39321，实得 %d", got)
	}
	// ④ 显式档：一律照办（运维可临时放宽/收紧，✗ 不夹）
	if got := computeToolOutputMax(envOf(map[string]string{"ZERG_TOOL_OUTPUT_MAX": "24000"})); got != 24000 {
		t.Fatalf("显式档应照办 24000，实得 %d", got)
	}
	// ⑤ 非法值 ⇒ 回落比例口径（不静默变 0）
	if got := computeToolOutputMax(envOf(map[string]string{"ZERG_TOOL_OUTPUT_MAX": "abc"})); got != toolOutputCeiling {
		t.Fatalf("非法显式档应回落比例口径 %d，实得 %d", toolOutputCeiling, got)
	}
}

// TestTruncateHonorsContextBudget —— A5 判据：预算给到 15% 后，同一长件必须**一次读到大半**，
// 而不是旧口径的 16000 残片（残片逼模型 --offset 拼 2–4 遍）。
func TestTruncateHonorsContextBudget(t *testing.T) {
	long := strings.Repeat("x", 200000)
	budget := computeToolOutputMax(envOf(nil)) // 缺省 = ceiling 150000
	got := truncate(long, budget)
	pre := len(got) - len(truncationSummary(long))
	if pre < 90000 {
		t.Fatalf("按 %d 预算应保留 ≥90000 字符前缀（旧口径只有 16000），实得 %d", budget, pre)
	}
	if !strings.Contains(got, "200000 bytes total") {
		t.Fatalf("摘要必须报总字节（否则残片仍不能答「多少」）")
	}
}
