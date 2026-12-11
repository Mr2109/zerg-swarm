// chat_search_session_test.go — S17 判据：SearchMessagesIn 按会话过滤（服务端 SQL 层）
// 两条：① 独有词只在 A 命中 ② 公共词搜 A ⇒ 全部属于 A

package chat

import (
	"testing"
)

func TestSearchMessagesInUniqueWord(t *testing.T) {
	st := newTestStore(t)

	seA, err := st.CreateSession("test", "desktop", "", "会话A")
	if err != nil {
		t.Fatalf("建会话A失败: %v", err)
	}
	seB, err := st.CreateSession("test", "desktop", "", "会话B")
	if err != nil {
		t.Fatalf("建会话B失败: %v", err)
	}

	// A 独有词
	for _, c := range []string{
		"alpha_unique_word in session A message one",
		"alpha_unique_word in session A message two",
	} {
		if _, err := st.AddMessage(&Message{SessionID: seA.ID, Role: "user", Content: c, Active: true, Timestamp: now()}); err != nil {
			t.Fatalf("写消息失败: %v", err)
		}
	}
	// B 不含该词
	for _, c := range []string{
		"beta content in session B message one",
		"beta content in session B message two",
	} {
		if _, err := st.AddMessage(&Message{SessionID: seB.ID, Role: "user", Content: c, Active: true, Timestamp: now()}); err != nil {
			t.Fatalf("写消息失败: %v", err)
		}
	}

	results, err := st.SearchMessagesIn("alpha_unique_word", 50, seA.ID)
	if err != nil {
		t.Fatalf("SearchMessagesIn 出错: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("A 独有词应命中 2 条，得到 %d", len(results))
	}
	for _, r := range results {
		if r.SessionID != seA.ID {
			t.Fatalf("结果泄漏到非目标会话: %s", r.SessionID)
		}
	}

	// 用同一词搜 B ⇒ 应 0 条
	resultsB, err := st.SearchMessagesIn("alpha_unique_word", 50, seB.ID)
	if err != nil {
		t.Fatalf("SearchMessagesIn 出错: %v", err)
	}
	if len(resultsB) != 0 {
		t.Fatalf("B 不应命中独有词，得到 %d", len(resultsB))
	}
}

func TestSearchMessagesInCommonWord(t *testing.T) {
	st := newTestStore(t)

	seA, err := st.CreateSession("test", "desktop", "", "会话A")
	if err != nil {
		t.Fatalf("建会话A失败: %v", err)
	}
	seB, err := st.CreateSession("test", "desktop", "", "会话B")
	if err != nil {
		t.Fatalf("建会话B失败: %v", err)
	}

	common := "shared_common_word"
	for _, c := range []string{
		common + " in session A message one",
		common + " in session A message two",
	} {
		if _, err := st.AddMessage(&Message{SessionID: seA.ID, Role: "user", Content: c, Active: true, Timestamp: now()}); err != nil {
			t.Fatalf("写消息失败: %v", err)
		}
	}
	for _, c := range []string{
		common + " in session B message one",
		common + " in session B message two",
	} {
		if _, err := st.AddMessage(&Message{SessionID: seB.ID, Role: "user", Content: c, Active: true, Timestamp: now()}); err != nil {
			t.Fatalf("写消息失败: %v", err)
		}
	}

	// 搜 A ⇒ 全部属于 A（不许漏进 B）
	results, err := st.SearchMessagesIn(common, 50, seA.ID)
	if err != nil {
		t.Fatalf("SearchMessagesIn 出错: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("公共词搜 A 应命中 2 条，得到 %d", len(results))
	}
	for _, r := range results {
		if r.SessionID != seA.ID {
			t.Fatalf("结果泄漏到非目标会话: %s", r.SessionID)
		}
	}
}
