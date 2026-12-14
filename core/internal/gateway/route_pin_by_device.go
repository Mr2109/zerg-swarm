package gateway

import (
	"encoding/json"
	"log"
	"sort"
	"strings"
)

// residentModelOn —— 按设备派（Mr2109 2026-12-14 定）：**指定了机器就以该机驻留的模型为准**。
//
// 为什么需要它（GAP-20261214-02 实测）：
//
//	对话默认模型是 qwen4-35b，而 pc01/edge-node 驻留的是 qwen38-strata-iq2xs。
//	调用方按"设备"派活（`zerg chat ask --machine pc01`）时，网关仍拿全局默认模型去该机找引擎
//	⇒ 找不到就 503 `route selection failed: 显式指定机器…`。
//	规矩是"设备是什么模型，就用什么模型做"，不是让调用方反查设备挂什么模型。
//
// 口径：
//
//	· 只在该机**确实驻留**时才改写（liveResidentState == resident）；
//	· 优先返回与请求模型同族/同名（不必要）；否则按名字排序取第一个驻留模型，保证确定性；
//	· 探不到任何驻留 ⇒ 返回 false，调用方保持原行为（fail-closed，绝不瞎猜）。
func (g *Gateway) residentModelOn(host, wantModel string) (string, bool) {
	cfg := g.currentConfig()
	if cfg == nil || host == "" {
		return "", false
	}
	// 先看请求的模型本身是否就驻留在该机（绝大多数情况走这条，零行为变化）
	if st, ok := g.liveResidentState(wantModel, host); ok && isResidentState(st) {
		return wantModel, true
	}
	var hits []string
	for m := range cfg.Models {
		if st, ok := g.liveResidentState(m, host); ok && isResidentState(st) && m != wantModel {
			hits = append(hits, m)
		}
	}
	if len(hits) == 0 {
		return "", false
	}
	sort.Strings(hits)
	return hits[0], true
}

// rewriteBodyModel —— 把请求体里的 model 改成实际要跑的模型名。
//
// 为什么要改：仅改路由不改请求体，上游会收到"它没有的模型名"，strict 的实现会直接 400。
// 这里按类型分派，避免对 forwardBody 的具体类型做假设（map 与 []byte 两种都见过）。
func rewriteBodyModel(body any, model string) any {
	switch b := body.(type) {
	case map[string]any:
		b["model"] = model
		return b
	case []byte:
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			log.Printf("⚠️ 按设备派：请求体不是 JSON 对象，跳过 model 改写（%v）", err)
			return body
		}
		m["model"] = model
		out, err := json.Marshal(m)
		if err != nil {
			return body
		}
		return out
	default:
		return body
	}
}

// isResidentState —— 「这枚卵此刻真在这台机器上跑着」的状态判定。
//
// 为什么要一个宽容判据：不同子端自报的 state 字面不一致（resident / loaded / ready / ok …），
// 写死一个字面量会让「按设备派」在别的子端上静默失效（本函数第一版就是这么错的：
// 只认 "resident"，而子端报的是别的字面 ⇒ 判不出驻留 ⇒ 仍然 503）。
// 口径：**排除**已知的"没有"语义（空 / absent / vanished / gone / declared / stopped），其余一律视为在。
func isResidentState(st string) bool {
	switch strings.ToLower(strings.TrimSpace(st)) {
	case "", "absent", "vanished", "gone", "declared", "stopped", "cold", "unloaded":
		return false
	}
	return true
}
