package gateway

// usage_tokens_test.go —— usage 回退只认 `completion_tokens`（2026-12-07 · GAP-20261207-10 真因）。
//
// 现场读数（插桩一行，真跑 pc01 抓到）：
//
//	branch=timings         outTok=15   outGen=0.318s   ⇒ 47 t/s（真值）
//	branch=usage_fallback  outTok=10729 outGen=1.379s  ⇒ 7780 t/s（灌水）
//	面板合并后 = 6329 t/s，而引擎自报 predicted_per_second = 45
//
// 根因：回退把 `total_tokens`（含 10k 提示词）当成 decode token。本用例钉死口径。

import "testing"

func TestUsageFallbackUsesCompletionTokensOnly(t *testing.T) {
	// 真实形态：total 里绝大部分是提示词
	body := []byte(`{"usage":{"prompt_tokens":10714,"completion_tokens":15,"total_tokens":10729}}`)
	if got := extractUsageTokensFromBytes(body); got != 15 {
		t.Fatalf("应只取 completion_tokens=15，实得 %d（取 total ⇒ 输出速率虚高几十倍）", got)
	}
}

// 负控位：只有 total、没有 completion ⇒ 不记（宁缺勿错）。
func TestUsageFallbackRejectsTotalOnly(t *testing.T) {
	body := []byte(`{"usage":{"prompt_tokens":10714,"total_tokens":10729}}`)
	if got := extractUsageTokensFromBytes(body); got != 0 {
		t.Fatalf("没有 completion_tokens 时应返回 0，实得 %d", got)
	}
}
