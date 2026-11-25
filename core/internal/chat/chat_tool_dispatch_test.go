package chat

import (
	"strings"
	"testing"
)

// 判据（2026-11-24 · 设计-主对话树 v0.6 I2）：
// 子对话只能由脑派出 —— 派发工具的三道闸必须真的拒，而不是"劝"。
func TestChatDispatchGates(t *testing.T) {
	SetDispatchHook(nil)
	defer SetDispatchHook(nil)

	// ① 拿不到会话 id ⇒ 拒（不知道自己是哪条主对话，就无从挂靠）
	if _, err := ExecuteChatDispatch(map[string]any{"goal": "g", "slice": "s"}); err == nil {
		t.Fatal("缺 _session_id 应拒派")
	}

	// ② goal 空 ⇒ 拒
	if _, err := ExecuteChatDispatch(map[string]any{"_session_id": "chat_x", "goal": "  ", "slice": "s"}); err == nil {
		t.Fatal("goal 为空应拒派")
	}

	// ② slice 空 ⇒ 拒
	if _, err := ExecuteChatDispatch(map[string]any{"_session_id": "chat_x", "goal": "g", "slice": ""}); err == nil {
		t.Fatal("slice 为空应拒派")
	}

	// ③ 落库未接线 ⇒ 拒（fail-closed：没接通就不假装派了）
	if _, err := ExecuteChatDispatch(map[string]any{"_session_id": "chat_x", "goal": "g", "slice": "s"}); err == nil {
		t.Fatal("hook 未注入应拒派")
	}
}

// 正控：闸都过 ⇒ 真调用 hook，且把 mainID/标题/归属都传对。
func TestChatDispatchPassesParentAndTitle(t *testing.T) {
	var gotMain, gotTitle, gotGoal, gotSlice string
	SetDispatchHook(func(mainID, title, goal, slice, machine string) (string, error) {
		gotMain, gotTitle, gotGoal, gotSlice = mainID, title, goal, slice
		return "chat_child_1", nil
	})
	defer SetDispatchHook(nil)

	// 不给 title ⇒ 取 goal 前 30 字（中文按字符切，不按字节）
	longGoal := strings.Repeat("派一路调研界面", 10)
	out, err := ExecuteChatDispatch(map[string]any{
		"_session_id": "chat_main_1",
		"goal":        longGoal,
		"slice":       "P60-UI",
	})
	if err != nil {
		t.Fatalf("应派成功，实得错误: %v", err)
	}
	if gotMain != "chat_main_1" {
		t.Fatalf("mainID 应透传 chat_main_1，实得 %q", gotMain)
	}
	if gotSlice != "P60-UI" {
		t.Fatalf("slice 应透传 P60-UI，实得 %q", gotSlice)
	}
	if gotGoal != longGoal {
		t.Fatal("goal 应原样透传")
	}
	if n := len([]rune(gotTitle)); n != 30 {
		t.Fatalf("缺省标题应取 goal 前 30 字符，实得 %d 个字符: %q", n, gotTitle)
	}
	if !strings.Contains(out, "chat_child_1") {
		t.Fatalf("回执应含子对话 id，实得: %q", out)
	}
}

// 显式 title 优先（不被 goal 覆盖）。
func TestChatDispatchExplicitTitleWins(t *testing.T) {
	var gotTitle string
	SetDispatchHook(func(mainID, title, goal, slice, machine string) (string, error) {
		gotTitle = title
		return "chat_child_2", nil
	})
	defer SetDispatchHook(nil)

	if _, err := ExecuteChatDispatch(map[string]any{
		"_session_id": "chat_m", "goal": "做X", "slice": "S1", "title": "调研界面",
	}); err != nil {
		t.Fatalf("应派成功: %v", err)
	}
	if gotTitle != "调研界面" {
		t.Fatalf("显式 title 应优先，实得 %q", gotTitle)
	}
}

// 判据（2026-11-24）：模型点名 machine 时必须原样透传（跨机并行），不点名才留空让上层继承。
func TestDispatchPassesExplicitMachine(t *testing.T) {
	var got string
	SetDispatchHook(func(mainID, title, goal, slice, machine string) (string, error) {
		got = machine
		return "child-1", nil
	})
	defer SetDispatchHook(nil)
	if _, err := ExecuteChatDispatch(map[string]any{
		"_session_id": "main-1", "goal": "做点事", "slice": "P60", "machine": "edge-node",
	}); err != nil {
		t.Fatalf("派发不该失败: %v", err)
	}
	if got != "edge-node" {
		t.Fatalf("machine 应透传 edge-node，实得 %q", got)
	}
	// 不点名 ⇒ 空串（由上层继承父机，不在这一层猜机器）
	ExecuteChatDispatch(map[string]any{"_session_id": "main-1", "goal": "做点事", "slice": "P60"})
	if got != "" {
		t.Fatalf("未点名时应为空串，实得 %q", got)
	}
}
