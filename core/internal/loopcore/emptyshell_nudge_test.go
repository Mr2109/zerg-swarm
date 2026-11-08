// emptyshell_nudge_test.go — 空壳兜底（run.go:538）：空壳轮之后恰好补一次「name 与参数都是空的」提示。
//
// 正控：第 1 轮真调用（有名字）→ 第 2 轮空壳（EmptyShells=true、零调用）→ 第 3 轮正常正文。
// 判据的关键在**下标**：提示是第 2 轮返回之后才追加进 msgs 的，
// ⇒ 它只可能出现在第 3 次推理看到的快照（seen[2]），第 2 次自己看不到（seen[1] 必为 0）。
package loopcore

import (
	"context"
	"strings"
	"testing"
)

func TestEmptyShellNudgeOnce(t *testing.T) {
	// 空壳的定义是内核的 EmptyShells 标志（run.go：toolAcc>0 且最终 ToolCalls 为空时置真），
	// 不是「ToolCalls 里塞一条无名调用」——后者仍算 1 条调用，不进兜底分支。
	emptyShell := Response{EmptyShells: true}
	infer, calls, seen := scriptInfer([]Response{
		zergToolCall("c1"), // 第 1 轮：真有名字 ⇒ 正常执行工具
		emptyShell,         // 第 2 轮：空壳，零有效调用
		{Content: "① 命令：zerg code find x ② 结果：零命中 ③ 结论：仍缺"}, // 第 3 轮：正常正文
	})
	d := Deps{Infer: infer, Exec: okExec, Tools: []map[string]any{{"type": "function", "function": map[string]any{"name": "zerg"}}}}
	res := Run(context.Background(), Config{MaxRounds: 8}, "m", "sys", nil, d)

	if len(*calls) != 3 {
		t.Fatalf("应 3 发（工具→空壳→正文），实得 %d 发", len(*calls))
	}

	countNudge := func(msgs []map[string]any) int {
		n := 0
		for _, m := range msgs {
			if m["role"] != "system" {
				continue
			}
			if s, ok := m["content"].(string); ok && strings.Contains(s, "name 与参数都是空的") {
				n++
			}
		}
		return n
	}

	if got := countNudge((*seen)[0]); got != 0 {
		t.Fatalf("第 1 发不该带空壳提示，实得 %d 条", got)
	}
	if got := countNudge((*seen)[1]); got != 0 {
		t.Fatalf("第 2 发（空壳那轮自身）不该已带提示，实得 %d 条", got)
	}
	if got := countNudge((*seen)[2]); got != 1 {
		t.Fatalf("第 3 发必须看到恰好 1 条空壳提示，实得 %d 条", got)
	}

	if strings.TrimSpace(res.Content) == "" {
		t.Fatal("正常正文轮应被交付，正文却为空")
	}
	if !strings.Contains(res.Content, "结论") {
		t.Fatalf("交付正文应来自第 3 轮正常正文，实得：%q", res.Content)
	}
}
