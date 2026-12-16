package chat

// chat_tool_dispatch.go — 脑派发子对话（B2 专用工具）
//
// ★ 2026-11-24 Mr2109 定（设计-主对话树 v0.6 §〇·二 / I2）：
//   子对话**只能由脑派出**，人不能手建（UI「新会话」已改成只建主对话）。
//   没有这条通道 ⇒ 一条子对话也建不出来（功能断链）。
//
// 为什么用**显式工具**而不是"正文里的派发指令"：
//   ① 工具调用有记录、可数、可拦；正文解析器看不见、还容易被引用文本误触发。
//   ② 用同一套 agent 工具链 ⇒ 复用观测/审计，不需要另造一套。
//
// 会话 id 从哪来：对话主路径在 `chat_handlers.go` 里给每次工具调用塞
// `targs["_session_id"] = id`（甲批 2026-09-10 的既有做法）⇒ 执行器直接读它。

import (
	"errors"
	"fmt"
	"strings"
)

// DispatchToolName 派发工具名（对模型可见）。
const DispatchToolName = "chat_dispatch"

// ChatDispatchMaxPerMain 每条主对话最多派几路子对话。
//
// 为什么要上限：派发＝新建一个带写权限的执行体。不限就是无限派生，
// 一棵树能自己长成森林，人再也看不清哪路在干什么。
const ChatDispatchMaxPerMain = 3

// dispatchHook —— 由 api 层注入的落库实现（chat 包不持有 ChatStore，避免依赖回环）。
// 入参：主对话 id、标题、目标、归属片、指定机器（空=继承主对话所在机器）。出参：新子对话 id。
var dispatchHook func(mainID, title, goal, slice, machine string) (string, error)

// SetDispatchHook 注入派发落库实现（core 启动时调用一次；重复调用覆盖，便于判据替换）。
func SetDispatchHook(fn func(mainID, title, goal, slice, machine string) (string, error)) {
	dispatchHook = fn
}

// ChatDispatchToolDefs 派发工具的定义（发给模型的 schema）。
func ChatDispatchToolDefs() []ChatToolDef {
	return []ChatToolDef{{
		Name: DispatchToolName,
		Desc: "派一路子对话去执行一件具体任务（你在主对话里判断「这件事该派人做」时用）。" +
			"派出的子对话会挂在当前主对话下面；它有自己的工作树，不会直接改主干。",
		Props: map[string]any{
			"goal": map[string]any{
				"type":        "string",
				"description": "要它干什么（一句话，含验收标准）",
			},
			"slice": map[string]any{
				"type":        "string",
				"description": "归属片（如 P60-UI / 意见池），用于归账与检索",
			},
			"title": map[string]any{
				"type":        "string",
				"description": "可选：子对话标题（缺省用 goal 前 30 字）",
			},
			"machine": map[string]any{
				"type":        "string",
				"description": "可选：指定跑在哪台机（缺省继承本主对话所在机器）。只在你想跨机并行时才填",
			},
		},
		Required: []string{"goal", "slice"},
	}}
}

// ExecuteChatDispatch 执行派发。
//
// 三道闸（都在这里判，宁可拒派也不派出一个说不清的活）：
// ① 拿不到当前会话 ⇒ 拒（不知道自己是哪条主对话，就无从挂靠）
// ② goal / slice 为空 ⇒ 拒（派出去的活必须说清"干什么"和"归属哪片"）
// ③ 落库实现未注入 ⇒ 拒（fail-closed：没接通就不假装派了）
//
// 上限（每条主对话 ≤3 路）在 api 侧的 hook 里判 —— 那里才数得到库。
func ExecuteChatDispatch(args map[string]any) (string, error) {
	sessionID := strings.TrimSpace(strOf(args["_session_id"]))
	if sessionID == "" {
		return "", errors.New("chat_dispatch: 拿不到当前会话（_session_id 缺失）⇒ 拒派")
	}
	goal := strings.TrimSpace(strOf(args["goal"]))
	if goal == "" {
		return "", errors.New("chat_dispatch: goal 不能为空（派出去的活必须说清要干什么）")
	}
	slice := strings.TrimSpace(strOf(args["slice"]))
	if slice == "" {
		return "", errors.New("chat_dispatch: slice 不能为空（必须归属到某一片）")
	}
	title := strings.TrimSpace(strOf(args["title"]))
	if title == "" {
		title = firstRunes(goal, 30)
	}
	if dispatchHook == nil {
		return "", errors.New("chat_dispatch: 派发通道未接线（SetDispatchHook 未调用）⇒ 拒派")
	}
	// 可选 machine：模型想跨机并行时点名一台；空 ⇒ 继承主对话所在机器（父子同机）。
	machine := strings.TrimSpace(strOf(args["machine"]))
	childID, err := dispatchHook(sessionID, title, goal, slice, machine)
	if err != nil {
		return "", fmt.Errorf("chat_dispatch: 派发失败: %w", err)
	}
	return fmt.Sprintf("已派出子对话 %s（标题：%s · 归属：%s）—— 它会挂在当前主对话下面，写入落自己的树。",
		childID, title, slice), nil
}

// strOf 宽容取字符串（模型给的不一定是 string）。
func strOf(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// firstRunes 取前 n 个字符（中文按字符，不按字节切）。
func firstRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
