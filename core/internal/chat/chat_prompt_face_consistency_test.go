// chat_prompt_face_consistency_test.go — 对话工具面提示「自相矛盾」的回归牙（GAP-20261101-01）
//
// 判据来源是 2026-11-04 实测的落库提示（sessions.system_prompt）与真跑命令：
//
//	① 权威段写「虫族 CLI 本版没有搜网命令…如实说做不到」，而拒执文案与命令树里写着正门是
//	   `zerg web search`（实测 `zerg web search test` rc=0、10 条命中）⇒ 模型被告知「做不到」，用户拿到假拒绝；
//	② 基础系统提示教「每条命令一个 <tool_call>{…}</tool_call>」（JSON），工具段又教 XML
//	   ⇒ 两套写法互相拉扯，实测吐出空的 <tool_call></tool_call>；
//	③ json 模板会话（edge-node）里同一段先教 JSON、末句又写「首选 XML」；
//	④ 「兼容 JSON 形态」示例被印成 {{…}}（花括号套两层）——照抄必是非法 JSON；
//	⑤ 权威段写「只有 zerg」，可 <tools> 里明明白白列着 doc_search（执行面 chat_tool_extra.go 也有它的分支）。
//
// 全部判据只读提示文本（纯函数），不联网、不起子进程。
package chat

import (
	"encoding/json"
	"strings"
	"testing"
)

// toolsSectionNames — 从渲染出来的 <tools> 段里取工具名（**读文本**，不读生成它的函数，
// 否则「两份清单分家」这条判据就跟着真源一起漂了）。
func toolsSectionNames(t *testing.T, prompt string) []string {
	t.Helper()
	i := strings.Index(prompt, "<tools>\n")
	j := strings.Index(prompt, "\n</tools>")
	if i < 0 || j < 0 || j <= i {
		t.Fatalf("提示里找不到 <tools> 段")
	}
	var defs []struct {
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	if err := json.Unmarshal([]byte(prompt[i+len("<tools>\n"):j]), &defs); err != nil {
		t.Fatalf("<tools> 段不是合法 JSON：%v", err)
	}
	var names []string
	for _, d := range defs {
		names = append(names, d.Function.Name)
	}
	return names
}

// TestPromptFaceNoSelfContradiction — A 处与 B 处说法必须一致，且与实际行为一致。
func TestPromptFaceNoSelfContradiction(t *testing.T) {
	xmlPrompt := BuildHermesToolPrompt(nil)                                      // 空 runtime = xml_function（与改前逐字节一致）
	jsonPrompt := BuildHermesToolPrompt(&ToolRuntime{ToolFormat: "json_in_tag"}) // edge-node：外部模板教 JSON

	// ① 搜网：有能力，正门是虫族命令；✗ 不许再写「没有这个能力/没有搜网命令」
	for name, p := range map[string]string{"xml": xmlPrompt, "json": jsonPrompt} {
		if strings.Contains(p, "没有搜网能力") || strings.Contains(p, "没有搜网命令") {
			t.Errorf("[%s] 提示仍写「没有搜网能力/没有搜网命令」——与实测 `zerg web search` rc=0 相反", name)
		}
		if !strings.Contains(p, "zerg web search") || !strings.Contains(p, "zerg web fetch") {
			t.Errorf("[%s] 提示没给搜网正门（zerg web search / zerg web fetch）", name)
		}
	}

	// ② 权威段的工具清单必须与 <tools> 段逐字一致（两份清单分家 = 自相矛盾）
	for name, p := range map[string]string{"xml": xmlPrompt, "json": jsonPrompt} {
		names := toolsSectionNames(t, p)
		want := "本对话可用的工具只有上面 <tools> 里这几个：" + strings.Join(names, "、") + "。"
		if !strings.Contains(p, want) {
			t.Errorf("[%s] 权威段与实际 <tools> 分家\n  want: %s\n  <tools>: %v", name, want, names)
		}
	}

	// ③ 同一份提示里只教一种调用写法：XML 会话不许再出现 JSON 示例，JSON 会话不许说「首选 XML」
	if strings.Contains(xmlPrompt, `{"name": "zerg", "arguments"`) {
		t.Errorf("XML 会话的提示里仍带 JSON 调用示例（两套写法互相拉扯）")
	}
	if !strings.Contains(xmlPrompt, "<parameter=command>zerg version</parameter>") {
		t.Errorf("XML 会话的提示缺可执行的 XML 示例")
	}
	if !strings.Contains(jsonPrompt, `{"name": "zerg", "arguments": {"command": "zerg version"}}`) {
		t.Errorf("JSON 会话的提示缺可执行的 JSON 示例")
	}
	if strings.Contains(jsonPrompt, "首选 XML") {
		t.Errorf("JSON 会话（edge-node 模板教 JSON）的提示仍写「首选 XML」——与本机模板相反")
	}

	// ④ 「兼容 JSON 形态」示例必须是**合法 JSON**（旧版印成 {{…}}，照抄即格式无效）
	for name, p := range map[string]string{"xml": xmlPrompt, "json": jsonPrompt} {
		if strings.Contains(p, "{{") {
			t.Errorf("[%s] 提示里有 {{（花括号套两层）——照抄是非法 JSON", name)
		}
	}
	if i := strings.Index(xmlPrompt, "（兼容 JSON 形态 "); i >= 0 {
		rest := xmlPrompt[i+len("（兼容 JSON 形态 "):]
		if k := strings.Index(rest, "，但**首选 XML**"); k > 0 {
			var obj map[string]any
			if err := json.Unmarshal([]byte(rest[:k]), &obj); err != nil {
				t.Errorf("「兼容 JSON 形态」的示例不是合法 JSON：%v\n  原文: %s", err, rest[:k])
			}
		}
	}

	// 改后原文留档（验收：go test -run TestPromptFaceNoSelfContradiction -v）
	t.Logf("【权威段·改后】\n%s", zergOnlyPromptSection())
	for _, line := range strings.Split(xmlPrompt, "\n") {
		if strings.HasPrefix(line, "每次函数调用") || strings.HasPrefix(line, "（兼容") ||
			strings.Contains(line, "<parameter=command>zerg version") {
			t.Logf("【XML 会话·改后】%s", line)
		}
	}
	for _, line := range strings.Split(jsonPrompt, "\n") {
		if strings.HasPrefix(line, "每次函数调用") || strings.HasPrefix(line, "（兼容") ||
			strings.Contains(line, `"name": "zerg"`) {
			t.Logf("【JSON 会话·改后】%s", line)
		}
	}
}
