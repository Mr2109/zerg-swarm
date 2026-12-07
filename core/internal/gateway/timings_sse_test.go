// timings_sse_test.go — 07-09/07-10（2026-12-07）：流式响应的 timings 必须被取到。
//
// 实测现场：pc01（strata）input 恒 0 / output 785 t/s，edge-node 1170 t/s（物理不可能）；
// 同刻 llama-server 两台 input/output 都有值。根因＝整段 SSE 不是 JSON，
// 旧 extractTimings 整包 Unmarshal 失败就放弃 ⇒ 落到 usage 回退（只记总量÷总耗时）。
//
// 夹具是**真抓的响应末块**（`curl -N ... stream:true` 于 pc01:9000），逐字保留。
//
// 负控（父代）：把 extractTimings 的 `err != nil` 分支改回 `return t, false` ⇒ 本测试必红。
package gateway

import (
	"testing"
	"time"
)

const sseRealTail = "data: {\"id\": \"chatcmpl-f22ff2e116624e569f6d1c59\", \"object\": \"chat.completion.chunk\", \"created\": 1796635271, \"model\": \"qwen3.8-flash-next-iq2_xs\", \"choices\": [{\"index\": 0, \"delta\": {}, \"finish_reason\": \"length\"}], \"usage\": {\"prompt_tokens\": 53, \"completion_tokens\": 8, \"total_tokens\": 61, \"prompt_tokens_details\": {\"cached_tokens\": 48}, \"completion_tokens_details\": {\"reasoning_tokens\": 8}}, \"timings\": {\"cache_n\": 48, \"prompt_n\": 53, \"prompt_ms\": 1967.8, \"prompt_per_token_ms\": 37.128, \"prompt_per_second\": 26.9, \"predicted_n\": 8, \"predicted_ms\": 227.3, \"predicted_per_token_ms\": 28.413, \"predicted_per_second\": 35.2, \"draft_n\": 6, \"draft_n_accepted\": 5}}\n\ndata: [DONE]\n"

func TestExtractTimingsFromSSE(t *testing.T) {
	body := []byte("data: {\"choices\":[{\"delta\":{\"content\":\"h\"}}]}\n\n" + sseRealTail)
	tt, ok := extractTimings(body)
	if !ok {
		t.Fatalf("流式末块带 timings，却没取到（旧 bug 复活：输入会恒 0、输出虚高）")
	}
	// 逐字段钉死（字面量，✗ 不用常量 —— 自指测试会让负控失效）
	if tt.InTokens != 53 {
		t.Fatalf("InTokens 期望 53，实得 %d", tt.InTokens)
	}
	// 速率口径（2026-12-07）：**优先采信引擎自报的 prompt_per_second**（本例 26.9）
	// ⇒ 由 53 ÷ 26.9 反算 ≈1970.3ms，与 n÷ms 的 1967.8ms 有零点几个毫秒差（引擎 pps 是四舍五入值）。
	// 因此这里给 ±10ms 容差，✗ 再钉死 ms 精确值。
	if d := tt.InGen - time.Duration(1967800)*time.Microsecond; d < -10*time.Millisecond || d > 10*time.Millisecond {
		t.Fatalf("InGen 期望 ≈1967.8ms（pps 口径下 ≈1970.3ms），实得 %v", tt.InGen)
	}
	if tt.OutTokens != 8 {
		t.Fatalf("OutTokens 期望 8，实得 %d", tt.OutTokens)
	}
	if d := tt.OutGen - time.Duration(227300)*time.Microsecond; d < -10*time.Millisecond || d > 10*time.Millisecond {
		t.Fatalf("OutGen 期望 ≈227.3ms（pps 口径），实得 %v", tt.OutGen)
	}
}

// 非流式整包仍要能取（回归位：修 SSE 不能把旧路子弄坏）。
func TestExtractTimingsFromWholeJSON(t *testing.T) {
	body := []byte(`{"usage":{"prompt_tokens":53,"completion_tokens":8},"timings":{"prompt_n":53,"prompt_ms":1967.8,"predicted_n":8,"predicted_ms":227.3}}`)
	tt, ok := extractTimings(body)
	if !ok || tt.InTokens != 53 || tt.OutTokens != 8 {
		t.Fatalf("整包 JSON 取 timings 失败：ok=%v in=%d out=%d", ok, tt.InTokens, tt.OutTokens)
	}
}

// 真的没有 timings ⇒ 必须 ok=false（✗ 编一个出来）。
func TestExtractTimingsAbsent(t *testing.T) {
	body := []byte("data: {\"choices\":[{\"delta\":{}}],\"usage\":{\"prompt_tokens\":10}}\n\ndata: [DONE]\n")
	if _, ok := extractTimings(body); ok {
		t.Fatalf("无 timings 时不该返回 ok=true（会拿混合数冒充两侧真值）")
	}
}

// ★ 引擎自报的 `*_per_second` 优先于 n÷ms（投机解码下二者可能不一致）。
// 实测现场：strata 末块 predicted_n=16 / predicted_ms=507.9（≈31.5 t/s），
// 但面板一度出现 6962 t/s —— 说明不能只按 n÷ms 自算，要以引擎口径为准。
func TestExtractTimingsPrefersPerSecond(t *testing.T) {
	// n=100, ms=1000 ⇒ 自算 100 t/s；但引擎自报 predicted_per_second=40
	body := []byte(`{"timings":{"prompt_n":100,"prompt_ms":1000,"prompt_per_second":50,"predicted_n":100,"predicted_ms":1000,"predicted_per_second":40}}`)
	tt, ok := extractTimings(body)
	if !ok {
		t.Fatalf("应取到 timings")
	}
	if got := float64(tt.OutTokens) / tt.OutGen.Seconds(); got < 39.9 || got > 40.1 {
		t.Fatalf("输出速率应取引擎自报 40 t/s，实得 %.2f", got)
	}
	if got := float64(tt.InTokens) / tt.InGen.Seconds(); got < 49.9 || got > 50.1 {
		t.Fatalf("输入速率应取引擎自报 50 t/s，实得 %.2f", got)
	}
}
