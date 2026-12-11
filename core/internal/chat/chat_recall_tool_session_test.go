// chat_recall_tool_session_test.go — S25 判据：**工具面** recall 的会话过滤（不是 CLI、不是 store 层）。
//
// 为什么单独立一条：服务端 `SearchMessagesIn` 早有判据（chat_search_session_test.go），
// CLI 也真机验过；但模型在对话里调的是 `RecallToolExec` → `SessionSearchExecute`，
// 那条路曾**完全忽略 session_id**（优先级 query > session_id）⇒ 恒退化成全局搜。
// 这条钉住「工具面也按会话过滤」。

package chat

import (
	"strings"
	"testing"
)

func TestRecallToolFiltersBySession(t *testing.T) {
	st := wireChatStore()
	if st == nil {
		t.Fatalf("对话库不可用（TestMain 应已隔离到临时库）")
	}

	seA, err := st.CreateSession("test", "desktop", "", "工具面会话A")
	if err != nil {
		t.Fatalf("建会话A失败: %v", err)
	}
	seB, err := st.CreateSession("test", "desktop", "", "工具面会话B")
	if err != nil {
		t.Fatalf("建会话B失败: %v", err)
	}

	const (
		wordA = "toolface_alpha_only_word"
		wordB = "toolface_beta_only_word"
		wordC = "toolface_common_word"
	)
	add := func(sid, content string) {
		if _, err := st.AddMessage(&Message{SessionID: sid, Role: "user", Content: content, Active: true, Timestamp: now()}); err != nil {
			t.Fatalf("写消息失败: %v", err)
		}
	}
	add(seA.ID, wordA+" 属于会话 A 的第一条")
	add(seA.ID, wordC+" 属于会话 A 的第二条")
	add(seB.ID, wordB+" 属于会话 B 的第一条")
	add(seB.ID, wordC+" 属于会话 B 的第二条")

	// 断言①：A 独有词 + session_id=A ⇒ 命中 A 的内容，且不含 B 的任何内容。
	out, err := RecallToolExec(map[string]any{"query": wordA, "session_id": seA.ID, "limit": 50})
	if err != nil {
		t.Fatalf("recall 执行失败: %v", err)
	}
	if !strings.Contains(out, wordA) {
		t.Fatalf("断言①：应命中 A 的独有词，实际输出=%s", clip(out))
	}
	if strings.Contains(out, wordB) || strings.Contains(out, "属于会话 B") {
		t.Fatalf("断言①：结果泄漏到会话 B，输出=%s", clip(out))
	}

	// 断言②：公共词 + session_id=A ⇒ 结果里不许出现会话 B 的内容。
	out2, err := RecallToolExec(map[string]any{"query": wordC, "session_id": seA.ID, "limit": 50})
	if err != nil {
		t.Fatalf("recall 执行失败: %v", err)
	}
	if !strings.Contains(out2, "属于会话 A") {
		t.Fatalf("断言②：公共词应命中 A，实际输出=%s", clip(out2))
	}
	if strings.Contains(out2, "属于会话 B") {
		t.Fatalf("断言②：公共词结果里混进了会话 B，输出=%s", clip(out2))
	}

	// 断言③：不给 session_id ⇒ 仍是全局搜（两边都能命中）——缺省语义不许被改坏。
	out3, err := RecallToolExec(map[string]any{"query": wordB, "limit": 50})
	if err != nil {
		t.Fatalf("recall 执行失败: %v", err)
	}
	if !strings.Contains(out3, wordB) {
		t.Fatalf("断言③：缺省 session_id 时应全局搜到 B 的内容，输出=%s", clip(out3))
	}
}

func clip(s string) string {
	if len(s) > 400 {
		return s[:400] + "…"
	}
	return s
}
