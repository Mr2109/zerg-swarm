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
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// rateTimings —— 解析后的两侧样本（零值 = 该侧不可用）。
type rateTimings struct {
	InTokens  int
	InGen     time.Duration
	OutTokens int
	OutGen    time.Duration
	// OutGenMS —— **实测**侧：引擎报的 predicted_ms（无则 0）。只用于面板并列显示，
	// 不参与 OutGen 的口径（口径仍以引擎自报 per_second 优先）。
	OutGenMS time.Duration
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
		// 流式响应整段是 `data: {...}\n\ndata: [DONE]`，整包不是 JSON ⇒ 退到末块扫描。
		return extractTimingsSSE(body)
	}
	tm := obj.Timings
	// GAP-20261207-09：引擎可能只给 prompt_n + prompt_per_second（无 prompt_ms，strata 实测）。
	// 旧门槛要求 PromptMS>0 ⇒ 输入 token 恒 0；耗时允许由后面的 prompt_per_second 分支回填。
	if tm.PromptN > 0 && (tm.PromptMS > 0 || tm.PromptPerSecond > 0) {
		t.InTokens = int(tm.PromptN)
		if tm.PromptMS > 0 {
			t.InGen = time.Duration(tm.PromptMS * float64(time.Millisecond))
		}
	}
	if t.InTokens > 0 && tm.PromptPerSecond > 0 {
		// ★ 引擎自报的每秒值优先（投机解码下 n÷ms 可能与之不一致；以引擎口径为准 —— 有用例 TestExtractTimingsPrefersPerSecond 钉住）。
		t.InGen = time.Duration(float64(t.InTokens) / tm.PromptPerSecond * float64(time.Second))
	}
	if tm.PredictedN > 0 && tm.PredictedMS > 0 {
		t.OutTokens = int(tm.PredictedN)
		t.OutGen = time.Duration(tm.PredictedMS * float64(time.Millisecond))
		t.OutGenMS = t.OutGen // 实测侧留档（不被 per_second 覆盖）
	}
	if t.OutTokens > 0 && tm.PredictedPerSec > 0 {
		t.OutGen = time.Duration(float64(t.OutTokens) / tm.PredictedPerSec * float64(time.Second))
	}
	return t, t.InTokens > 0 || t.OutTokens > 0
}

// extractTimingsSSE —— 在 SSE 响应体里从**末块往前**找带 `timings` 的 data 块。
//
// 为什么要它（实测 2026-12-07）：strata 后端的流式响应末块**确实带** timings
// （`{"usage":{...},"timings":{"prompt_n":53,"prompt_ms":1967.8,"predicted_n":8,"predicted_ms":227.3}}`），
// 但整段 SSE 不是合法 JSON ⇒ 旧实现整包 Unmarshal 失败后直接放弃，落到 usage 回退
// （只记总量、按总耗时除）⇒ 面板输入恒 0、输出虚高（pc01 785 t/s、edge-node 1170 t/s，物理不可能）。
func extractTimingsSSE(body []byte) (rateTimings, bool) {
	if !bytes.Contains(body, []byte("data:")) {
		return rateTimings{}, false
	}
	lines := bytes.Split(body, []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		ln := bytes.TrimSpace(lines[i])
		if !bytes.HasPrefix(ln, []byte("data:")) {
			continue
		}
		payload := bytes.TrimSpace(bytes.TrimPrefix(ln, []byte("data:")))
		if len(payload) == 0 || payload[0] != '{' || !bytes.Contains(payload, []byte(`"timings"`)) {
			continue
		}
		var obj struct {
			Timings struct {
				PromptN         float64 `json:"prompt_n"`
				PromptMS        float64 `json:"prompt_ms"`
				PromptPerSecond float64 `json:"prompt_per_second"`
				PredictedN      float64 `json:"predicted_n"`
				PredictedMS     float64 `json:"predicted_ms"`
				PredictedPerSec float64 `json:"predicted_per_second"`
			} `json:"timings"`
		}
		if err := json.Unmarshal(payload, &obj); err != nil {
			continue
		}
		var t rateTimings
		tm := obj.Timings
		// GAP-20261207-09（SSE 末块同病）：同非流式路径的门槛放宽。
		if tm.PromptN > 0 && (tm.PromptMS > 0 || tm.PromptPerSecond > 0) {
			t.InTokens = int(tm.PromptN)
			if tm.PromptMS > 0 {
				t.InGen = time.Duration(tm.PromptMS * float64(time.Millisecond))
			}
		}
		// ★ 引擎自报的 `prompt_per_second` 优先（投机解码下 n÷ms 与它可能不一致；以引擎口径为准）。
		if t.InTokens > 0 && tm.PromptPerSecond > 0 {
			t.InGen = time.Duration(float64(t.InTokens) / tm.PromptPerSecond * float64(time.Second))
		}
		if tm.PredictedN > 0 && tm.PredictedMS > 0 {
			t.OutTokens = int(tm.PredictedN)
			t.OutGen = time.Duration(tm.PredictedMS * float64(time.Millisecond))
		}
		if t.OutTokens > 0 && tm.PredictedPerSec > 0 {
			t.OutGen = time.Duration(float64(t.OutTokens) / tm.PredictedPerSec * float64(time.Second))
		}
		if t.InTokens > 0 || t.OutTokens > 0 {
			return t, true
		}
	}
	return rateTimings{}, false
}

// recordRate —— 统一入口：有 timings 用真值两侧，无则退回旧口径（输出 ÷ 总耗时）。
func (g *Gateway) recordRate(host string, body []byte, elapsed time.Duration) {
	if g.rateWin == nil || host == "" {
		return
	}
	if t, ok := extractTimings(body); ok {
		rateDebug(host, "timings", len(body), t.InTokens, t.InGen, t.OutTokens, t.OutGen, elapsed)
		g.rateWin.AddSplit(host, t.InTokens, t.InGen, t.OutTokens, t.OutGen)
		if t.OutGenMS > 0 {
			g.rateWin.AddMeasuredOut(host, t.OutTokens, t.OutGenMS)
		}
		return
	}
	if tok := extractUsageTokensFromBytes(body); tok > 0 && elapsed > 0 {
		rateDebug(host, "usage_fallback", len(body), 0, 0, tok, elapsed, elapsed)
		g.rateWin.Add(host, tok, elapsed)
		return
	}
	rateDebug(host, "dropped", len(body), 0, 0, 0, 0, elapsed)
}

// rateDebug —— 速率录音单点取证（默认关，零开销）。
//
// 为什么要有它（GAP-20261207-10）：面板 output 读数 2645 t/s 而引擎真值 45 t/s，
// 读码已排除「没采到」，只剩「采错了」——而「哪条分支、分母多少」只有运行时知道。
// 开关：ZERG_RATE_DEBUG=<文件路径>（追加写，一行一次采样）。生产不设即零开销。
func rateDebug(host, branch string, bodyLen, inTok int, inGen time.Duration, outTok int, outGen, elapsed time.Duration) {
	path := os.Getenv("ZERG_RATE_DEBUG")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s host=%s branch=%s body=%dB inTok=%d inGen=%.3fs outTok=%d outGen=%.3fs elapsed=%.3fs\n",
		time.Now().Format(time.RFC3339Nano), host, branch, bodyLen, inTok, inGen.Seconds(), outTok, outGen.Seconds(), elapsed.Seconds())
}
