package loopcore

// xml_quote_not_badformat_test.go —— 正文里**引用** XML 标签不算坏格式（2026-12-09 S144X@edge-node 实测）。
//
// 病：lane 被问「这类标签怎么触发」，模型在回答里逐字写 `<tool_call>` / `</parameter></function>`，
// 从未打算调用工具 ⇒ 旧判据把它记成「解析失败」连击 5 次 ⇒ 判 bad_format 死（lane 空手）。
// 判据：真调用必带 `<function=` 或 `<parameter=`；纯引用两者皆无 ⇒ 走文本路径。

import (
	"context"
	"testing"
)

func TestRun_XMLQuoteInProseIsNotBadFormat(t *testing.T) {
	quote := "含 `</parameter></function>` 但没有 `<tool_call>` 开标签的句子，模型若逐字回显即触发。"
	infer, calls, _ := scriptInfer([]Response{
		{Content: quote}, {Content: quote}, {Content: quote},
		{Content: quote}, {Content: quote}, {Content: quote},
	})
	d := Deps{
		Infer: infer,
		Exec:  okExec,
		Tools: []map[string]any{{"type": "function", "function": map[string]any{"name": "zerg"}}},
	}
	res := Run(context.Background(), Config{MaxRounds: 8}, "m", "sys",
		[]map[string]any{{"role": "user", "content": "解释一下这类标签"}}, d)

	if res.ExitKind == "bad_format" {
		t.Fatalf("把「正文引用标签」判成坏格式（误伤仍在）· Err=%q", res.Err)
	}
	// 注意：纯文本回答**本来就该 1 轮收尾**（natural），这里只钉「不得被判 bad_format 死」。
	if len(*calls) == 0 {
		t.Fatal("应当至少跑 1 轮推理")
	}
	if res.Content == "" {
		t.Fatal("应把自己的回答原样交付，实得空正文")
	}
}
