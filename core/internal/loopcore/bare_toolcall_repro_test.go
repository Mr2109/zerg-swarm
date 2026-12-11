package loopcore

// bare_toolcall_repro_test.go —— 2026-12-08 实测样本：strata 后端吐出的工具块**缺 `<function=…>` 行**，
// 参数名 `argv`、值是 JSON 数组，末尾还多一个孤立 `</function>`。三条路（S2X/S4X/S5X）因此 0 次工具、
// 退码 9（缺口 `GAP-20261207-13`）。
//
// 本件只钉一件事：**解析器本身能不能认领这个样本**（工具面给全的前提）。
// 认领得到 ⇒ 病在调用侧（工具面被收走时不会重试认领）；认领不到 ⇒ 病在解析侧。

import "testing"

const reproBareBlock = "<tool_call>\n<parameter=argv>\n[\"zerg\", \"gap\", \"ls\", \"--state\", \"仍缺\"]\n</parameter>\n</function>\n</tool_call>"

func zergFaceTools() []map[string]any {
	return []map[string]any{
		{
			"type": "function",
			"function": map[string]any{
				"name": "zerg",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"command": map[string]any{"type": "string"},
						"argv":    map[string]any{"type": "array"},
					},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name": "write_file",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"path":    map[string]any{"type": "string"},
						"content": map[string]any{"type": "string"},
					},
				},
			},
		},
	}
}

func TestRepairBareToolCall_ReproStrataArgvNoFunctionLine(t *testing.T) {
	calls := repairBareXMLToolCalls(reproBareBlock, zergFaceTools())
	if len(calls) != 1 {
		t.Fatalf("该样本应被认领成 1 次工具调用（argv 只有 `zerg` 声明），实得 %d：%+v", len(calls), calls)
	}
	if calls[0].Name != "zerg" {
		t.Fatalf("认领到的工具名应是 zerg，实得 %q", calls[0].Name)
	}
	if v, _ := calls[0].Args["argv"].(string); v == "" {
		t.Fatalf("argv 的值应原样带出，实得 %+v", calls[0].Args)
	}
}
