package gateway

import (
	"encoding/json"
	"testing"
)

// 判据（2026-11-27 · 控制层连坐治本）：被拦的工具**从工具表摘掉**，其余工具与请求字段原样保留。
//
// 病：控制层扫整张工具表，任一非 allow 即 403 整发。Hermes 主对话恒带 delegate_task/memory/
// cronjob_manage ⇒ 本地模型一发都用不了，UI 还显示成「API 密钥被拒绝」。
func TestStripToolsByNameRemovesBlockedKeepsRest(t *testing.T) {
	body := []byte(`{"model":"m","messages":[{"role":"user","content":"hi"}],"tools":[
		{"type":"function","function":{"name":"memory","parameters":{}}},
		{"type":"function","function":{"name":"fs_read","parameters":{}}},
		{"type":"function","function":{"name":"delegate_task","parameters":{}}}
	],"tool_choice":{"type":"function","function":{"name":"memory"}}}`)

	got, err := stripToolsByName(body, []string{"memory", "delegate_task"})
	if err != nil {
		t.Fatalf("摘工具失败: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(got, &m); err != nil {
		t.Fatalf("摘后不是合法 JSON: %v", err)
	}
	tools, _ := m["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("应只剩 1 只工具，实得 %d", len(tools))
	}
	fn, _ := tools[0].(map[string]any)["function"].(map[string]any)
	if name, _ := fn["name"].(string); name != "fs_read" {
		t.Fatalf("应保留 fs_read，实得 %q", name)
	}
	if tc, _ := m["tool_choice"].(string); tc != "auto" {
		t.Fatalf("tool_choice 点名了被摘工具 ⇒ 应回落 auto，实得 %v", m["tool_choice"])
	}
	if msgs, _ := m["messages"].([]any); len(msgs) != 1 {
		t.Fatalf("messages 不许动，实得 %d 条", len(msgs))
	}
}

// 反向探针：不点名任何工具 ⇒ 工具表原样（不许顺手清空）。
func TestStripToolsByNameNoopWhenNothingBlocked(t *testing.T) {
	body := []byte(`{"model":"m","tools":[{"type":"function","function":{"name":"fs_read"}}]}`)
	got, err := stripToolsByName(body, nil)
	if err != nil {
		t.Fatalf("空名单不该报错: %v", err)
	}
	var m map[string]any
	_ = json.Unmarshal(got, &m)
	if tools, _ := m["tools"].([]any); len(tools) != 1 {
		t.Fatalf("空名单应原样保留工具表，实得 %d", len(tools))
	}
}
