package api

import (
	"os"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// 待修补 #44：提示词里的工作目录必须由运行时解析（写死路径在公开/机群版会被脱敏成占位符）。
// 本机解析结果必须与改动前的字面文本逐字相同——否则提示词内容被悄悄改了。
func TestChatSystemPromptResolvedIsLiteralOnThisMachine(t *testing.T) {
	got := chatSystemPromptResolved()
	if strings.Contains(got, "{{REPO_ROOT}}") {
		t.Fatalf("占位符未被替换：%q", got)
	}
	root := statepath.WorkspaceRoot()
	if root == "" {
		t.Skip("本测试机解析不出工作目录（非常规环境）")
	}
	want := "工作目录是虫族项目根（" + root + "）"
	if !strings.Contains(got, want) {
		t.Fatalf("提示词里没有解析出的工作目录；期望包含 %q", want)
	}
	// 注意：断言的是**常量**里不得写死路径（替换后的正文在本机本来就含真实路径，那是应该的）。
	// 写死路径一旦回到常量，公开快照脱敏后机群就会指向不存在的目录（待修补 #44 的根因）。
	if strings.Contains(chatSystemPrompt, "<volume-path>") || strings.Contains(chatSystemPrompt, "/Users/node-local") {
		t.Fatalf("chatSystemPrompt 常量里又出现了写死的私有路径")
	}
	if !strings.Contains(chatSystemPrompt, "{{REPO_ROOT}}") {
		t.Fatalf("chatSystemPrompt 常量里缺少 {{REPO_ROOT}} 占位符")
	}
}

// TestChatToolWiringFormatAndGuard — 接线牙（行为①/③），盯的是 chat_handlers.go 的**次序**：
//
//	① 两条 send 路径都必须把 se.Machine 推出的格式交给提示构建
//	   （✗ 以 progRT 非 nil 为条件 —— 那正是 edge-node 会话拿到 XML 的机制）；
//	③ 执行面闸必须是 ChatExecGuardFace（含「撤面未撤执」补集），且在 tool_search /
//	   kb_search 的执行分支**之前**（拒执先于分发；执行器代码保留 ⇒ 分支必须还在）。
func TestChatToolWiringFormatAndGuard(t *testing.T) {
	raw, err := os.ReadFile("chat_handlers.go")
	if err != nil {
		t.Fatalf("读 chat_handlers.go 失败：%v", err)
	}
	src := string(raw)

	// ★ GAP-20261026-01：SendMessage 的格式跟**本轮钉机**走（`pinMachine`，空值已提前回落
	//   `se.Machine`）；SendMessageTool 仍按 `se.Machine`。两处都必须是**按机器直算**这种写法，
	//   ✗ 退化回「progRT 非 nil 才定格式」（那正是 edge-node 会话拿到 XML 的机制）。
	nFormat := strings.Count(src, "chat.PromptFormatRuntime(progRT, se.Machine, id)") +
		strings.Count(src, "chat.PromptFormatRuntime(progRT, pinMachine, id)")
	if nFormat != 2 {
		t.Errorf("格式接线点应为 2（SendMessageTool=se.Machine ＋ SendMessage=pinMachine），实测 %d", nFormat)
	}
	if strings.Contains(src, "progRT.ToolFormat = chat.ToolFormatForMachine") {
		t.Errorf("旧写法回来了：格式只在 progRT 非 nil 时定 ⇒ 渐进关掉时 edge-node 退回 XML")
	}

	if n := strings.Count(src, "chat.ChatExecGuardFace(id, name, targs)"); n != 2 {
		t.Errorf("执行面闸应为 2（两条路），实测 %d", n)
	}
	guard := strings.Index(src, "chat.ChatExecGuardFace(id, name, targs)")
	if guard < 0 {
		t.Fatalf("找不到执行面闸 ChatExecGuardFace")
	}
	for _, branch := range []string{
		`if name == "tool_search"`,    // 非流式
		`if name == "kb_search"`,      // 非流式
		`else if name == "kb_search"`, // 流式
	} {
		i := strings.Index(src, branch)
		if i < 0 {
			t.Fatalf("找不到执行分支 %s（执行器应保留，本单只加拒执不删代码）", branch)
		}
		if i < guard {
			t.Errorf("分发分支 %s 出现在执行面闸之前 ⇒ 拒执晚于执行", branch)
		}
	}
}
