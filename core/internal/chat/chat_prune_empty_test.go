package chat

import "testing"

// TestPruneEmptySessions —— 对话-卫生-2516 判据：
// 「一条消息都没有」的会话是空壳，必须能清；有消息的会话一个都不许动。
func TestPruneEmptySessions(t *testing.T) {
	st := newTestStore(t)
	empty, err := st.CreateSession("ornith-1.5-35b", "desktop", "", "空壳会话")
	if err != nil {
		t.Fatalf("建会话：%v", err)
	}
	used, err := st.CreateSession("ornith-1.5-35b", "desktop", "", "有消息的会话")
	if err != nil {
		t.Fatalf("建会话：%v", err)
	}
	if _, err := st.AddMessage(&Message{SessionID: used.ID, Role: "user", Content: "hi", Active: true}); err != nil {
		t.Fatalf("写消息：%v", err)
	}

	n, err := st.PruneEmptySessions(0)
	if err != nil {
		t.Fatalf("PruneEmptySessions：%v", err)
	}
	if n < 1 {
		t.Fatalf("应至少清掉 1 个空壳，实得 %d", n)
	}
	if _, gerr := st.GetSession(empty.ID); gerr == nil {
		t.Fatal("空壳会话应已被删")
	}
	if _, gerr := st.GetSession(used.ID); gerr != nil {
		t.Fatalf("有消息的会话不该被删：%v", gerr)
	}
}
