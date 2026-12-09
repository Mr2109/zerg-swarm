package loopcore

// bad_format_escalation_test.go —— 坏格式**连续两轮完全相同**时，判死之前必须**先点名纠正一次**。
//
// 实测依据（2026-12-09）：S131X@edge-node、S138X@pc01 吐同一段残片（`<tool_call>` 在、`<function=…>` 行不在），
// 连续两轮被记「格式无效」后直接判 `bad_format` 收工 ⇒ lane 空手。模型从未被告知缺哪一行。
// 本件钉两件事：① 纠正后能继续（不死）② 纠正内容指名缺 `<function=…>`（不是泛泛「再试一次」）。

import (
	"context"
	"strings"
	"testing"
)

// 缺 <function=…> 行的残片（有开闭标签，参数直接挂在 tool_call 下）
const reproNoFunctionLine = `<tool_call><parameter=argv>["zerg","gap","ls","--state","仍缺"]</parameter></tool_call>`

func TestRun_BadFormatRepeat_EscalatesBeforeDying(t *testing.T) {
	infer, calls, seen := scriptInfer([]Response{
		{Content: reproNoFunctionLine}, // 坏格式 1（先走「缺函数名」教学分支，不计连击）
		{Content: reproNoFunctionLine}, // 坏格式 2（连击 1）
		{Content: reproNoFunctionLine}, // 坏格式 3（连击 2 且与上轮逐字相同 ⇒ 旧版此处判死）
		zergToolCall("c1"),             // 纠正后照做
		{Content: "结论：完成。"},            // 收尾
	})
	// 两个工具 ⇒ 裸块无法唯一认领（修复器返回 nil）⇒ 才真正走到「坏格式」分支。
	d := Deps{
		Infer: infer,
		Exec:  okExec,
		Tools: []map[string]any{
			{"type": "function", "function": map[string]any{"name": "zerg"}},
			{"type": "function", "function": map[string]any{"name": "other"}},
		},
	}
	res := Run(context.Background(), Config{MaxRounds: 8}, "m", "sys",
		[]map[string]any{{"role": "user", "content": "查一下"}}, d)

	if res.ExitKind == "bad_format" {
		t.Fatalf("连续两轮坏格式后仍直接判死（修前形态）· Err=%q", res.Err)
	}
	if len(*calls) < 3 {
		t.Fatalf("纠正后应继续跑（≥3 轮），实得 %d 轮", len(*calls))
	}
	// 第 3 轮入参必须带点名纠正，且指名缺 <function=
	if !hasNoFunctionHint((*seen)[3]) {
		t.Fatalf("第 4 轮入参应含「缺 <function=…>」纠正，实际没有")
	}
	if res.ExitKind != "natural" {
		t.Fatalf("应 natural 收尾，实得 %q", res.ExitKind)
	}
}

func hasNoFunctionHint(msgs []map[string]any) bool {
	for _, m := range msgs {
		// 只认**本纠正独有**的措辞（通用「格式无效」提示里也有 `<function=工具名>`，不能当判据）
		if c, _ := m["content"].(string); strings.Contains(c, "参数不能直接跟在") {
			return true
		}
	}
	return false
}
