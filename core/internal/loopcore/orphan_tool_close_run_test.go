package loopcore

// orphan_tool_close_run_test.go —— 残片（只有闭标签、没有 `<tool_call>` 开标签）的**两态判据**。
//
// 修前形态（2026-12-08 实测 9 次）：残片 ⇒ 无 ToolCalls ⇒ 无进展 ⇒ no_progress 判死（lane 空手）。
// 修后形态：识别为「格式坏」⇒ 回一轮格式反馈（`orphanToolCloseHint`）⇒ 下一轮正常出工具调用 ⇒ natural 收尾。
//
// 三格判据：① 轮数 ≥3（说明回了反馈、没死）② ExitKind=natural ③ 反馈只出现一轮（成功轮后剥净）。

import (
	"context"
	"strings"
	"testing"
)

const reproOrphanClose = "</parameter>\n</function>\n</tool_call>"

func TestRun_OrphanToolClose_NudgedThenContinues(t *testing.T) {
	infer, calls, seen := scriptInfer([]Response{
		{Content: reproOrphanClose}, // 残片轮：只有闭标签
		zergToolCall("c1"),          // 真工具调用轮
		{Content: "结论：完成。"},         // 收尾
	})
	d := Deps{
		Infer: infer,
		Exec:  okExec,
		Tools: []map[string]any{{"type": "function", "function": map[string]any{"name": "zerg"}}},
	}
	res := Run(context.Background(), Config{MaxRounds: 6}, "m", "sys",
		[]map[string]any{{"role": "user", "content": "查一下"}}, d)

	if res.ExitKind == "no_progress" {
		t.Fatalf("残片轮被当成无进展判死（修前形态仍在）· 推理轮数=%d", len(*calls))
	}
	if len(*calls) < 3 {
		t.Fatalf("应至少 3 轮推理（残片→反馈→工具→收尾），实得 %d", len(*calls))
	}
	// 第 2 轮入参必须带格式反馈（模型确实看到了）
	if !hasOrphanNudge((*seen)[1]) {
		t.Fatalf("第 2 轮入参应含残片格式反馈，实际没有")
	}
	// 第 3 轮必须已剥净（提示只服务一发）
	if hasOrphanNudge((*seen)[2]) {
		t.Fatalf("成功一轮后残片反馈应剥净，实际仍在（会带毒进 checkpoint）")
	}
	if res.ExitKind != "natural" {
		t.Fatalf("应 natural 收尾，实得 ExitKind=%q", res.ExitKind)
	}
}

func hasOrphanNudge(msgs []map[string]any) bool {
	for _, m := range msgs {
		if c, _ := m["content"].(string); strings.Contains(c, OrphanToolCloseMark) {
			return true
		}
	}
	return false
}
