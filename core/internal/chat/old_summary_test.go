package chat

// old_summary_test.go — #06 判据：一次压缩只留最新一份摘要。
//
// 病灶：旧摘要若落在保护头部（CompactProtectFirstN）内，MarkCompacted 扫不到 ⇒
// 它会一直 active，和新摘要一起占上下文，且新摘要重复旧内容（滚雪球）。

import "testing"

func TestMarkOldSummariesCompacted_KeepsOnlyLatest(t *testing.T) {
	st := newTestStore(t)
	se, err := st.CreateSession("ornith-1.5-35b", "desktop", "", "旧摘要归档")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	add := func(content string) int64 {
		id, err := st.AddMessage(&Message{SessionID: se.ID, Role: "user", Content: content, Active: true, Timestamp: 1})
		if err != nil {
			t.Fatalf("写消息失败: %v", err)
		}
		return id
	}
	add("【历史摘要】旧A")
	add("【历史摘要】旧B")
	add("普通消息")
	keep := add("【历史摘要】最新")

	n, err := st.MarkOldSummariesCompacted(se.ID, keep)
	if err != nil {
		t.Fatalf("归档失败: %v", err)
	}
	if n != 2 {
		t.Fatalf("应归档 2 条旧摘要，实得 %d", n)
	}
	act, err := st.GetActiveMessages(se.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(act) != 2 {
		t.Fatalf("active 应为 2 条（普通 + 最新），实得 %d", len(act))
	}
	for _, m := range act {
		if m.ID == keep {
			continue
		}
		if m.Content == "【历史摘要】旧A" || m.Content == "【历史摘要】旧B" {
			t.Fatalf("旧摘要仍在 active：%q", m.Content)
		}
	}
	// 幂等：再跑一次归零
	if n2, _ := st.MarkOldSummariesCompacted(se.ID, keep); n2 != 0 {
		t.Fatalf("幂等重跑应归档 0 条，实得 %d", n2)
	}
}
