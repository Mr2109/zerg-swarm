package api

// chat_bad_round_face_test.go — 压缩·01 发送面判据：
//   ① 坏格式轮（assistant ∧ tool_calls 空 ∧ 行首信封）在发送面上被剥、且带剥除标记；reasoning 同剥。
//   ② 正常轮（tool_calls 非空）里被引用的 `<function=` 片段**一个字节都不动**
//      —— 改前无闸直剥，实测 30 条正常轮里 7 条被误剥（最狠 23003 B → 1127 B）。

import (
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

func TestHistoryMsgStripsOnlyBadRounds(t *testing.T) {
	bad := &chat.Message{
		Role: "assistant",
		Content: "<tool_call>\n<function=zerg>\n<parameter=command>zerg fs write a.go --yes\n" +
			"rc=0，after sha 728bfcc9e7d26a94。\n结论：写盘完成。",
		// 思考里也带同一族残片（真库 21 条 assistant 的 reasoning 含 `<tool_call`），但**不是**正文前缀
		// —— 若是前缀，SplitReasoningForHistory 会按「正文重复了思考」先剪掉，剥除就不再触发。
		Reasoning: "先把补丁落到仓外，再回读。\n<tool_call>\n<function=zerg>\n<parameter=command>",
	}
	out := historyMsg(bad)
	body, _ := out["content"].(string)
	if strings.Contains(body, "<tool_call") || strings.Contains(body, "<parameter=") {
		t.Fatalf("坏轮正文里的残片必须剥掉，实得：%q", body)
	}
	// 坏轮的正文从第一个未闭合信封起整段是残片（无法判定信封在哪结束）⇒ 发送面上**整段降级为标记**，
	// 这正是「不把坏轮当上下文发回去」的本意；原文仍在库里（chat 包的 TestAddMessageMarksBadRoundKeepsOriginal 对拍）。
	if body != chat.BadFormatStripNote {
		t.Fatalf("坏轮发送面应只剩剥除标记，实得：%q", body)
	}
	if rc, _ := out["reasoning_content"].(string); strings.Contains(rc, "<parameter=") {
		t.Fatalf("reasoning 里的同族残片也要剥：%q", rc)
	}
}

func TestHistoryMsgLeavesParsedRoundsIntact(t *testing.T) {
	// 正常轮：真解析出了调用，正文里引用 `<function=` 只是叙述 —— 零字节改动。
	content := "这条命令分三步：\n<tool_call>\n{\"command\":\"zerg help\"}\n</tool_call>\n" +
		"其中 `<function=zerg>` 是 XML 形态的写法示例。"
	m := &chat.Message{Role: "assistant", Content: content, ToolCalls: `[{"name":"zerg"}]`}
	out := historyMsg(m)
	if got, _ := out["content"].(string); got != content {
		t.Fatalf("正常轮正文被改了：\n before=%q\n after =%q", content, got)
	}
	if strings.Contains(out["content"].(string), chat.BadFormatStripNote) {
		t.Fatal("正常轮不得出现剥除标记")
	}
}

func TestStripBadReasoningDropsResidualEnvelope(t *testing.T) {
	// 信封在句中出现 ⇒ StripBadRound 按「行首」判据不动它；但坏轮的思考不得回灌信封 ⇒ 整段降级为标记。
	if got := chat.StripBadReasoning("让我看看 <tool_call> 里缺了什么。"); got != chat.BadFormatStripNote {
		t.Fatalf("残留信封的思考应整段降级，实得 %q", got)
	}
	// 没有信封的思考原样保留（不因「这一轮坏」就把思考也删了）。
	const clean = "先读 core/internal/version/version.go，再贴第 12 行原文。"
	if got := chat.StripBadReasoning(clean); got != clean {
		t.Fatalf("无信封的思考必须原样保留，实得 %q", got)
	}
}
