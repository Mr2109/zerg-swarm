// timings.go —— 从引擎响应里取「输入（预填）/输出（生成）」两侧真值（2026-12-07 · UI 速率拆分 A）。
//
// 为什么要它：旧口径 rateWin.Add(host, tok, time.Since(genStart)) 是「输出 token ÷ 总耗时(含预填)」，
// 面板显示的既低估输出、又不体现输入。llama.cpp / 兼容引擎在响应体里给 `timings`：
//
//	{"prompt_n":25,"prompt_ms":182.5,"predicted_n":32,"predicted_ms":653.8}
//
// 有就用真值；没有就退回旧口径（只记输出，输入留空 —— 不拿混合数冒充输入）。
package gateway

import (
	"encoding/json"
	"time"
)

// rateTimings —— 解析后的两侧样本（零值 = 该侧不可用）。
type rateTimings struct {
	InTokens  int
	InGen     time.Duration
	OutTokens int
	OutGen    time.Duration
}

// extractTimings 从响应体（非流式整包 / 流式末块）取 timings。
func extractTimings(body []byte) (rateTimings, bool) {
	var t rateTimings
	if len(body) == 0 {
		return t, false
	}
	var obj struct {
		Timings struct {
			PromptN         float64 `json:"prompt_n"`
			PromptMS        float64 `json:"prompt_ms"`
			PredictedN      float64 `json:"predicted_n"`
			PredictedMS     float64 `json:"predicted_ms"`
			PromptPerSecond float64 `json:"prompt_per_second"`
			PredictedPerSec float64 `json:"predicted_per_second"`
		} `json:"timings"`
	}
	if err := json.Unmarshal(body, &obj); err != nil {
		return t, false
	}
	tm := obj.Timings
	if tm.PromptN > 0 && tm.PromptMS > 0 {
		t.InTokens = int(tm.PromptN)
		t.InGen = time.Duration(tm.PromptMS * float64(time.Millisecond))
	}
	if tm.PredictedN > 0 && tm.PredictedMS > 0 {
		t.OutTokens = int(tm.PredictedN)
		t.OutGen = time.Duration(tm.PredictedMS * float64(time.Millisecond))
	}
	return t, t.InTokens > 0 || t.OutTokens > 0
}

// recordRate —— 统一入口：有 timings 用真值两侧，无则退回旧口径（输出 ÷ 总耗时）。
func (g *Gateway) recordRate(host string, body []byte, elapsed time.Duration) {
	if g.rateWin == nil || host == "" {
		return
	}
	if t, ok := extractTimings(body); ok {
		g.rateWin.AddSplit(host, t.InTokens, t.InGen, t.OutTokens, t.OutGen)
		return
	}
	if tok := extractUsageTokensFromBytes(body); tok > 0 && elapsed > 0 {
		g.rateWin.Add(host, tok, elapsed)
	}
}
