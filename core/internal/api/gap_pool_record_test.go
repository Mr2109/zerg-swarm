package api

import "testing"

// 判据（2026-11-24 Mr2109：「缺口账 看不出每条的状态」）：
// 两个池的字段名不同 —— 意见池用 `status`，缺口账用 `state`（仍缺/已解/不做）。
// 解析必须两者都认，且**以 status 优先**（意见池的语义不变）。
func TestParseGapRecordStateFallback(t *testing.T) {
	// 缺口账形态：只有 state
	g := parseGapRecord([]byte(`{"cid":"GAP-20261124-03","state":"已解","raw":"症状"}`))
	if g.CID != "GAP-20261124-03" {
		t.Fatalf("cid 解析错: %+v", g)
	}
	if g.Status != "已解" {
		t.Fatalf("缺口账的 state 应回落到 status，实得 %q", g.Status)
	}

	// 意见池形态：有 status ⇒ 用它，不被 state 覆盖
	g2 := parseGapRecord([]byte(`{"cid":"CAND-1","status":"pending","state":"已解"}`))
	if g2.Status != "pending" {
		t.Fatalf("status 应优先，实得 %q", g2.Status)
	}

	// 两者都没有 ⇒ 空（前端显空，不编）
	g3 := parseGapRecord([]byte(`{"cid":"x"}`))
	if g3.Status != "" {
		t.Fatalf("两者都没有时状态应为空，实得 %q", g3.Status)
	}
}
