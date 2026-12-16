package chat

// chat_tool_face_unify_test.go — 对话工具面「单一真源」的牙（2026-11-04 收敛 · 2026-11-08 增写门）
//
// 判据（各自可变异自证）：
//  ① BuildToolsParam() 与工具面真源 ChatFaceToolDefs() **逐项相等**（名称/描述/schema 三格）——
//     两个面同一个真源 ⇒ 不可能再「<tools> 列着 X、tools 参数只有 zerg」；
//  ② 恰好四项 [zerg, doc_search, write_file, patch_file]（✗ 不许第五项——契约变更必须显式拍板）；
//  ③ doc_search **端到端可执行**：模型发 {name:"doc_search"} ⇒ agent.ExecuteTool 真路由到
//     chat 执行器，并在临时文档根上真命中夹具 marker（不是「未知工具」，也不是空转）；
//  ④ zerg 零回归：schema 逐字等于 ChatZergToolParam()，且真跑一条命令 rc=0。
// ⑤ 写门也走 ExecuteTool 真路由（✗ 只认个名字：注册了但执行面不认 ⇒ 模型调了被拒）。

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/agent"
	"github.com/Mr2109/zerg-swarm/core/internal/version"
)

// ① tools 参数 ↔ 工具面真源：逐项（名称/描述/schema）相等。
func TestChatToolsParamMatchesHermesFaceDefs(t *testing.T) {
	RegisterChatExtraTools()
	got := BuildToolsParam()
	defs := ChatFaceToolDefs()
	if len(got) != len(defs) {
		t.Fatalf("tools 参数 %d 项 ≠ 工具面定义 %d 项（双源漂移）", len(got), len(defs))
	}
	for i, d := range defs {
		fn, ok := got[i]["function"].(map[string]any)
		if !ok {
			t.Fatalf("第 %d 项缺 function：%v", i, got[i])
		}
		if fn["name"] != d.Name {
			t.Errorf("第 %d 项名称 %v ≠ 真源 %q", i, fn["name"], d.Name)
		}
		if fn["description"] != d.Desc {
			t.Errorf("%s 描述与真源不一致（两处各写一份文案的征兆）", d.Name)
		}
		params, _ := fn["parameters"].(map[string]any)
		if !reflect.DeepEqual(params["properties"], d.Props) {
			t.Errorf("%s 参数 schema 与真源不一致", d.Name)
		}
		if !reflect.DeepEqual(params["required"], d.Required) {
			t.Errorf("%s required 与真源不一致", d.Name)
		}
	}
}

// ② 恰好四项，且 <tools> 段与 tools 参数同一清单（第五项出现即红）。
func TestChatFaceExactlyZergAndDocSearch(t *testing.T) {
	RegisterChatExtraTools()
	var names []string
	for _, m := range BuildToolsParam() {
		fn, _ := m["function"].(map[string]any)
		nm, _ := fn["name"].(string)
		names = append(names, nm)
	}
	want := []string{ZergCmdToolName, "doc_search", WriteFileToolName, PatchFileToolName,
		FsWriteToolName, FsPatchToolName, FsReadToolName,
		RecallToolName,
		DispatchToolName} // T7：4→7；★2026-11-24 Mr2109 拍板 7→8（加 chat_dispatch，脑派发子对话）
	// ★ 2026-12-09（Mr2109 拍板 P3「召回工具常驻」）：8→9，加 recall。
	//   口径变更不是为了让测试变绿 —— 是把「模型必须能自己搜回被压缩的原文」这条
	//   从设计变成契约；改这里必须同时能说清为什么要加。
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("对话工具面应恰 %v，实得 %v（✗ 不许出现清单外的工具）", want, names)
	}
	if got := toolsSectionNames(t, BuildHermesToolPrompt(nil)); !reflect.DeepEqual(got, names) {
		t.Fatalf("<tools> 段与 tools 参数分家：%v ≠ %v", got, names)
	}
}

// ③ doc_search 端到端：模型发调用 ⇒ agent 名字解析 ⇒ ChatGate ⇒ chat 执行器真检索。
// 夹具走与 docs 取源根用例同一套隔离（ZERG_WORKSPACE / ZERG_DOCS_ALT 指临时目录）。
func TestDocSearchEndToEndViaExecuteTool(t *testing.T) {
	RegisterChatExtraTools()
	_, alt := isolateDocsRoots(t)
	const marker = "DOCSEARCH-E2E-MARKER-20261104"
	writeDocsFixture(t, alt, version.Tag, marker, 3)

	ec := agent.NewExecContext(ChatToolsWorkDir)
	ec.AgentName = "chat"
	res := ec.ExecuteTool(context.Background(), "doc_search",
		map[string]any{"query": marker}, &ChatGate{})
	if res.Error != "" {
		t.Fatalf("doc_search 端到端执行失败（名字没进 agent 执行路由 ⇒ 模型一调就是「未知工具」）：%s", res.Error)
	}
	if !strings.Contains(res.Content, marker) {
		t.Fatalf("doc_search 未真检索到夹具 marker（执行器没真跑/检索被改）：%.400q", res.Content)
	}
}

// ④ zerg 零回归：schema 逐字不变 ＋ 真跑一条命令。
func TestZergToolZeroRegression(t *testing.T) {
	RegisterChatExtraTools()
	var got map[string]any
	for _, m := range BuildToolsParam() {
		if fn, _ := m["function"].(map[string]any); fn["name"] == ZergCmdToolName {
			got = m
			break
		}
	}
	if got == nil {
		t.Fatalf("tools 参数里找不到 zerg")
	}
	if want := ChatZergToolParam(); !reflect.DeepEqual(got, want) {
		t.Fatalf("zerg schema 漂了\n got: %v\nwant: %v", got, want)
	}
	if _, err := zergBinaryPath(); err != nil {
		t.Skipf("跳过真跑段（本机没有 zerg 可执行件）：%v", err)
	}
	ec := agent.NewExecContext(ChatToolsWorkDir)
	ec.AgentName = "chat"
	res := ec.ExecuteTool(context.Background(), ZergCmdToolName,
		map[string]any{"command": "zerg version"}, &ChatGate{})
	if res.Error != "" {
		t.Fatalf("ExecuteTool(zerg) 失败：%s", res.Error)
	}
	if !strings.HasPrefix(res.Content, "rc=0\n") {
		t.Errorf("ExecuteTool(zerg) 读数不符：%.300q", res.Content)
	}
}
