// content_json_accounting_test.go — 正文 JSON 工具调用的**记账面**实测（GAP-20261107-12）。
//
// 病状（实测 chat_20261107_174744_a1340f）：本地卵把工具调用当**正文 JSON** 吐
// （content=`{"command":"zerg …"}`、结构化 tool_calls 为空），`parseTextToolCalls` 容错提取后
// 内核照常执行；但记账面有没有把「这一次调用」记成一条可引用回执，过去没有测试钉住。
// 后果是三处：历史装配里结果成孤儿、回执集查不到（判「没有任何真实回执」）、模型反复重读。
//
// 本文件钉四件事（全部走**真实** `Run`，不手搓结果）：
//
//	A. 正文 JSON 形态的调用（ToolCall.ID 为空，与 parseTextToolCalls 产出一致）
//	   ⇒ Trace.CallID 由内核补齐、assistant 落库带 tool_calls、tool 落库带同一个 tool_call_id；
//	B. 该回执可被 Claim 引用并通过裁决（keep，不是 retract）；
//	C. 结构化 tool_calls 路径行为不变（调用次数、终局、正文逐字节一致）；
//	D. 一次命令 = 一条 trace = 一个回执（正文 JSON 与结构化不叠加执行）。
package loopcore

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// capturePersist — 逐步落库的记账面（真跑 Run，收 PersistRecord）。
func capturePersist() (func(PersistRecord) error, *[]PersistRecord) {
	var recs []PersistRecord
	return func(rec PersistRecord) error {
		recs = append(recs, rec)
		return nil
	}, &recs
}

func TestContentJSONCall_GetsStableAccounting(t *testing.T) {
	persist, recs := capturePersist()
	execN := 0
	// ★ ID 为空 = parseTextToolCalls 从正文 JSON 提取出来的调用（结构化路径内核给的是真 id）。
	infer, calls := mockInfer([]Response{
		{ToolCalls: []ToolCall{{ID: "", Name: "read", Args: map[string]any{"path": "exec.go"}, RawArgs: `{"path":"exec.go"}`}}},
		{Content: "已完成"},
	})
	res := Run(context.Background(), Config{MaxRounds: 3}, "m", "sys", nil, Deps{
		Infer:      infer,
		PersistMsg: persist,
		Exec: func(ctx context.Context, name string, args map[string]any) (string, string, error) {
			execN++
			return memberExecOut, "3ms", nil
		},
	})

	if *calls < 2 || execN != 1 {
		t.Fatalf("用例装置不成立：infer=%d exec=%d（应 infer≥2 / exec=1）", *calls, execN)
	}
	if len(res.Traces) != 1 {
		t.Fatalf("应恰好 1 条 trace（一次命令 = 一条 trace），实际 %d", len(res.Traces))
	}
	callID := strings.TrimSpace(res.Traces[0].CallID)
	if callID == "" {
		t.Fatal("正文 JSON 形态的调用没有 trace id ⇒ 回执集查不到（本用例要的就是这个 id）")
	}

	// ① assistant 落库：tool_calls 里必须带**同一个** id（标准 OpenAI 形态）
	var asst, toolMsg *PersistRecord
	for i := range *recs {
		r := &(*recs)[i]
		switch r.Role {
		case "assistant":
			if r.Meta != nil && r.Meta["tool_calls"] != nil {
				asst = r
			}
		case "tool":
			toolMsg = r
		}
	}
	if asst == nil {
		t.Fatalf("assistant 逐步落库没有 tool_calls（记账丢失）：%+v", *recs)
	}
	b, err := json.Marshal(asst.Meta["tool_calls"])
	if err != nil {
		t.Fatalf("tool_calls 不可序列化: %v", err)
	}
	var entries []map[string]any
	if err := json.Unmarshal(b, &entries); err != nil || len(entries) != 1 {
		t.Fatalf("assistant.tool_calls 应有 1 条，实际 %s（err=%v）", string(b), err)
	}
	if got, _ := entries[0]["id"].(string); got != callID {
		t.Fatalf("assistant.tool_calls[0].id=%q ≠ trace.CallID=%q（同一 id 必须三处一致）", got, callID)
	}
	if got, _ := entries[0]["type"].(string); got != "function" {
		t.Fatalf("tool_calls[0].type 应为 function，实际 %q", got)
	}
	if fn, _ := entries[0]["function"].(map[string]any); fn == nil || fn["name"] != "read" {
		t.Fatalf("tool_calls[0].function 形态不对：%+v", entries[0]["function"])
	}

	// ② tool 落库：tool_call_id 必须与 assistant 同值 ⇒ 历史重装不再成孤儿
	if toolMsg == nil {
		t.Fatalf("tool 逐步落库缺失：%+v", *recs)
	}
	if got, _ := toolMsg.Meta["tool_call_id"].(string); got != callID {
		t.Fatalf("tool.tool_call_id=%q ≠ trace.CallID=%q（配对断了）", got, callID)
	}
	if got, _ := toolMsg.Meta["tool_name"].(string); got != "read" {
		t.Fatalf("tool.tool_name 应为 read，实际 %q", got)
	}

	// ③ 该回执可被引用并通过裁决（B）
	claims := []Claim{{Text: "我读了 exec.go 第 12 行", ReceiptID: callID, Quote: "strings.TrimSpace(s)"}}
	chk := VerifyOutputClaims(claims, res.Traces)
	if !chk.Declared || len(chk.Results) != 1 || chk.Results[0].Verdict != VerdictKeep {
		t.Fatalf("引用真实回执应判 keep，实际 %+v", chk.Results)
	}
	if chk.HasFailure() {
		t.Fatalf("引用真实回执不得判命中失败：%s", ClaimFailureDetail(chk))
	}
	t.Logf("正文 JSON 调用记账：call_id=%s（assistant/tool/trace 三处一致）", callID)
}

// TestContentJSONCall_StructuredPathUnchanged — C：结构化路径零回归。
// 与 A 同装置，只把 ID 换成结构化调用本来的 "1"：调用次数/终局/正文必须完全一致。
func TestContentJSONCall_StructuredPathUnchanged(t *testing.T) {
	persist, _ := capturePersist()
	execN := 0
	infer, _ := mockInfer([]Response{
		{ToolCalls: []ToolCall{{ID: "1", Name: "read", Args: map[string]any{"path": "exec.go"}, RawArgs: `{"path":"exec.go"}`}}},
		{Content: "已完成"},
	})
	res := Run(context.Background(), Config{MaxRounds: 3}, "m", "sys", nil, Deps{
		Infer:      infer,
		PersistMsg: persist,
		Exec: func(ctx context.Context, name string, args map[string]any) (string, string, error) {
			execN++
			return memberExecOut, "3ms", nil
		},
	})
	if execN != 1 || len(res.Traces) != 1 {
		t.Fatalf("结构化路径行为变了：exec=%d traces=%d", execN, len(res.Traces))
	}
	if res.ExitKind != "natural" || res.Content != "已完成" {
		t.Fatalf("结构化路径终局/正文变了：kind=%q content=%q", res.ExitKind, res.Content)
	}
	if got := strings.TrimSpace(res.Traces[0].CallID); got != "1" {
		t.Fatalf("结构化调用的 CallID 应原样保留 \"1\"，实际 %q", got)
	}
}

// TestContentJSONCall_NoDoubleExecution — D：一次命令 = 一条 trace = 一个回执。
// 正文 JSON 与结构化 tool_calls 若同时出现，解析层必须在**同一轮**里只产一次调用
// （chat 层的闸：len(res.ToolCalls)>0 时不再 parseTextToolCalls）；内核侧再兜一层：
// 同一批里同 id 的重复调用不重复执行。
func TestContentJSONCall_NoDoubleExecution(t *testing.T) {
	persist, _ := capturePersist()
	execN := 0
	infer, _ := mockInfer([]Response{
		{ToolCalls: []ToolCall{
			{ID: "call_1_1", Name: "read", Args: map[string]any{"path": "exec.go"}, RawArgs: `{"path":"exec.go"}`},
			{ID: "call_1_1", Name: "read", Args: map[string]any{"path": "exec.go"}, RawArgs: `{"path":"exec.go"}`},
		}},
		{Content: "已完成"},
	})
	res := Run(context.Background(), Config{MaxRounds: 3}, "m", "sys", nil, Deps{
		Infer:      infer,
		PersistMsg: persist,
		Exec: func(ctx context.Context, name string, args map[string]any) (string, string, error) {
			execN++
			return memberExecOut, "3ms", nil
		},
	})
	if execN != 1 {
		t.Fatalf("同一 id 的重复调用被执行了 %d 次（应 1 次）", execN)
	}
	if len(res.Traces) != 1 {
		t.Fatalf("同一 id 应只留 1 条 trace，实际 %d", len(res.Traces))
	}
}
