// chat_tool_recall.go — recall 工具定义 + 执行器（S8 · 2026-12-09）
// 设计: 注册表已标 L0（chat_tool_registry.go:55），但提示词定义表缺它 ⇒ 模型拿不到 schema。
// 本件补上定义与执行器，使 L0 数量与提示词常驻一致（判据 chat_tool_registry_l0_test.go）。
//
// 执行器直接复用 SessionSearchExecute（chat_tool_session_search.go）——不重写查询逻辑。

package chat

import (
	"fmt"
	"strings"
)

// RecallToolName — recall 工具名（注册表与提示词定义表共用）。
const RecallToolName = "recall"

// recallToolDef — recall 工具定义（提示词 L0 常驻）。
//
// 描述: 按关键词在**本会话**内检索历史消息，返回命中的消息原文片段（压缩后的旧内容也可取回）。
// 参数: query（string, required）/ limit（integer, optional）/ session_id（string, optional，空=当前会话）。
func recallToolDef() ChatToolDef {
	return ChatToolDef{
		Name: RecallToolName,
		Desc: "按关键词在**本会话**内检索历史消息，返回命中的消息原文片段（压缩后的旧内容也可取回）",
		Props: map[string]any{
			"query": map[string]any{
				"type":        "string",
				"description": "搜索关键词（必填）",
			},
			"limit": map[string]any{
				"type":        "integer",
				"description": "返回条数上限（可选，默认 20）",
			},
			"session_id": map[string]any{
				"type":        "string",
				"description": "会话 ID（可选，空=当前会话）",
			},
		},
		Required: []string{"query"},
	}
}

// RecallToolExec — recall 工具执行器。
//
// 直接复用 SessionSearchExecute（chat_tool_session_search.go）的实现路径——不重写查询逻辑。
// args: query（必填）/ limit（可选）/ session_id（可选，空=当前会话）。
//
// ★ 2026-12-09（父代接线）：签名与 SessionSearchToolExec 对齐（只吃 args，内部取 wireChatStore）。
//
//	原来带 *ChatStore 参数 ⇒ 分发处（chat_tool_extra.go 的 switch）根本拿不到 store，
//	写了也调不到 —— 实测 grep 全仓零调用点。
func RecallToolExec(args map[string]any) (string, error) {
	st := wireChatStore()
	if st == nil {
		return "", fmt.Errorf("对话库未就绪：recall 无法检索（请确认主控已初始化对话库）")
	}
	out, err := SessionSearchExecute(args, st)
	// ★ 2026-12-09（父代接线 S15 的打点件）：一次 recall 调用 = 一次召回动作，
	//   落一行事件给 RBR_undo 当分子。打点失败绝不影响主流程（只 debug 级日志）。
	if err == nil {
		sid, _ := args["session_id"].(string)
		q, _ := args["query"].(string)
		hits := 0
		for _, ln := range strings.Split(out, "\n") {
			if strings.TrimSpace(ln) != "" {
				hits++
			}
		}
		_ = RecordRecallEvent(sid, q, hits)
	}
	return out, err
}
