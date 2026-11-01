package chat

// compact_boundary_test.go — #04 判据：压缩边界 = 「开始压那一刻的 id 快照」。
//
// 规则（设计稿 §A3）：摘要生成要几十秒，期间新到的消息**不得**被标成已压缩 ——
// 否则用户刚说的话会凭空消失。MarkCompacted 只吃传进来的 id 列表，从不重新查询。

import "testing"

func TestMarkCompacted_OnlySnapshotIDs(t *testing.T) {
	st := newTestStore(t)
	se, err := st.CreateSession("example-35b-v2", "desktop", "", "边界快照")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	add := func(c string) int64 {
		id, err := st.AddMessage(&Message{SessionID: se.ID, Role: "user", Content: c, Active: true, Timestamp: 1})
		if err != nil {
			t.Fatalf("写消息失败: %v", err)
		}
		return id
	}
	id1 := add("一")
	id2 := add("二")
	snapshot := []int64{id1, id2} // 压缩开始时捕获
	id3 := add("三（压缩期间到达）")

	if err := st.MarkCompacted(se.ID, snapshot); err != nil {
		t.Fatalf("MarkCompacted 失败: %v", err)
	}
	act, err := st.GetActiveMessages(se.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(act) != 1 || act[0].ID != id3 {
		t.Fatalf("应只剩压缩期间新到的那条（id=%d），实得 %d 条", id3, len(act))
	}

	// 幂等：重跑同一份快照不改结果
	if err := st.MarkCompacted(se.ID, snapshot); err != nil {
		t.Fatalf("幂等重跑失败: %v", err)
	}
	if act2, _ := st.GetActiveMessages(se.ID); len(act2) != 1 || act2[0].ID != id3 {
		t.Fatalf("幂等性破坏：active=%d", len(act2))
	}
}
