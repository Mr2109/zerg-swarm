package chat

// bad_round_test.go — 压缩·01 判据：坏格式轮的机判特征 · 入库只标不删 · 取证面只回原文。
//
// 三组断言（每组都带反例，防止判据被「放宽到永真」）：
//   A 判据矩阵：真库 14 条坏轮形态判真；正常轮（tool_calls 非空 / 正文引用标签 / 纯文本）判假。
//   B 入库处置：坏轮 content 原文一字不差（只标不删）、suspect 列 = bad_tool_round。
//   C 取证面：ListSuspectMessages 只回被标的那些，正文仍是原文。

import (
	"strings"
	"testing"
)

func TestIsBadToolRoundMatrix(t *testing.T) {
	cases := []struct {
		name      string
		content   string
		toolCalls string
		wantBad   bool
		wantWhy   string // 空 = 不比对原因串
	}{
		// ── 判真：五种真实形态各取一例（样本取自 ~/.zerg-chat/chat.db 2026-11-05 现读）──
		{"连吐45次", strings.Repeat("<tool_call>\n", 45), "", true, "连吐 45 次"},
		{"信封开了没闭合", "<tool_call>\n<function=zerg>\n<parameter=command>zerg fs write x", "", true, "没闭合"},
		{"信封重复且无闭标签", "<tool_call>\n<tool_call>\n<tool_call>", "", true, "连吐 3 次"},
		{"半截JSON夹正文", "先看这段\n<tool_call>{\"<thinking>\"}\n正文继续", "", true, ""},
		{"开闭齐全但形态非法", "<tool_call>\n<function=zerg>\n<arguments>\n<command>zerg code show a.go:1\n</parameter>\n</function>\n</tool_call>", "", true, "形态非法"},
		{"tool_calls为空串", "<tool_call>\n{}", "", true, ""},
		// ── 判假（反例，一条都不能挂）──
		{"正常轮有tool_calls", "<tool_call>\n{\"path\":\"a\"}\n</tool_call>", `[{"name":"zerg"}]`, false, ""},
		{"正文行首引用但已解析", "<tool_call>\n{}\n</tool_call>", `[{"name":"zerg"}]`, false, ""},
		{"句中反引号引用", "工具结果标签是 `<tool_call>`，里面没有 ID 字段。", "", false, ""},
		{"纯文本无标签", "第 12 行原文：\n```go\nconst Version = \"2.5.13\"\n```", "", false, ""},
		{"tool_calls是null串", "正常回答，无标签", "null", false, ""},
		// 开闭齐全且内里合法（<function=…>+<parameter=…>）⇒ 格式没坏：库里若因历史原因没记 tool_calls，
		// 也不能把它当坏轮在发送面上剥（这是 chat_strip_reasoning_early_exit_test.go 里
		// TestSendSurfaceNormalTurnUntouched 的同一条约束）。
		{"合法信封但tool_calls空", "已核过三件，build rc=0。\n<tool_call>\n<function=zerg>\n<parameter=command>zerg help</parameter>\n</function>\n</tool_call>", "", false, ""},
	}
	for _, c := range cases {
		bad, why := IsBadToolRound(c.content, c.toolCalls)
		if bad != c.wantBad {
			t.Fatalf("%s: want bad=%v got %v（why=%q）", c.name, c.wantBad, bad, why)
		}
		if c.wantBad && c.wantWhy != "" && !strings.Contains(why, c.wantWhy) {
			t.Fatalf("%s: 原因串要含 %q，实得 %q", c.name, c.wantWhy, why)
		}
		if !c.wantBad && why != "" {
			t.Fatalf("%s: 判假时不得给原因，实得 %q", c.name, why)
		}
	}
}

func TestAddMessageMarksBadRoundKeepsOriginal(t *testing.T) {
	st := newTestStore(t)
	se, err := st.CreateSession("example-35b-v2", "desktop", "", "坏格式轮标记")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	bad := strings.Repeat("<tool_call>\n", 45) + "结论：这一步需要人拍板。"
	id, err := st.AddMessage(&Message{SessionID: se.ID, Role: "assistant", Content: bad, Active: true, Timestamp: 1})
	if err != nil {
		t.Fatalf("写消息失败: %v", err)
	}

	var suspect, content string
	if err := st.db.QueryRow(`SELECT COALESCE(suspect, ''), content FROM messages WHERE id = ?`, id).
		Scan(&suspect, &content); err != nil {
		t.Fatalf("回读失败: %v", err)
	}
	// ① 标记落了（机读）
	if suspect != SuspectBadToolRound {
		t.Fatalf("坏轮必须标 %q，实得 %q", SuspectBadToolRound, suspect)
	}
	// ② 原文一字不差（只标不删 —— 本判据的要害）
	if content != bad {
		t.Fatalf("原文被改动：len %d → %d", len(bad), len(content))
	}

	// ③ 正常回答（正文只是引用标签）不标
	normal := "工具结果标签是 `<tool_call>`，没有 ID 字段——不编造。"
	if _, err := st.AddMessage(&Message{SessionID: se.ID, Role: "assistant", Content: normal, Active: true, Timestamp: 2}); err != nil {
		t.Fatalf("写正常轮失败: %v", err)
	}
	// ④ 真解析出了调用的轮不标
	if _, err := st.AddMessage(&Message{SessionID: se.ID, Role: "assistant", Content: "<tool_call>\n{\"path\":\"a\"}\n</tool_call>", ToolCalls: `[{"name":"zerg"}]`, Active: true, Timestamp: 3}); err != nil {
		t.Fatalf("写调用轮失败: %v", err)
	}

	var marked int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE session_id = ? AND COALESCE(suspect,'') = ?`, se.ID, SuspectBadToolRound).Scan(&marked); err != nil {
		t.Fatalf("计数失败: %v", err)
	}
	if marked != 1 {
		t.Fatalf("只该有 1 条被标（坏轮），实得 %d 条", marked)
	}
}

func TestListSuspectMessagesReturnsOriginalText(t *testing.T) {
	st := newTestStore(t)
	se, err := st.CreateSession("example-35b-v2", "desktop", "", "取证面")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	bad := "<tool_call>\n<function=zerg>\n<parameter=command>zerg help"
	if _, err := st.AddMessage(&Message{SessionID: se.ID, Role: "assistant", Content: bad, Active: true, Timestamp: 1}); err != nil {
		t.Fatalf("写坏轮失败: %v", err)
	}
	if _, err := st.AddMessage(&Message{SessionID: se.ID, Role: "user", Content: "读一下 version.go", Active: true, Timestamp: 2}); err != nil {
		t.Fatalf("写用户消息失败: %v", err)
	}
	got, err := st.ListSuspectMessages(se.ID)
	if err != nil {
		t.Fatalf("查取证面失败: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("取证面只该回 1 条，实得 %d 条", len(got))
	}
	if got[0].Content != bad || got[0].Suspect != SuspectBadToolRound {
		t.Fatalf("取证面必须回原文：content=%q suspect=%q", got[0].Content, got[0].Suspect)
	}
}
