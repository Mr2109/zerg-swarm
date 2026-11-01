package chat

// pruned_content_test.go — #03 判据：剪枝只写「发送版」，库里的原文一个字不动。
//
// 现状（改前）：PruneOldToolResults 直接 UPDATE messages SET content='[旧工具输出已清空…]'
// ⇒ 原文永久丢失，session_search 也只剩占位符。
// 改后：写 pruned_content；Content 保原文；发送面（historyMsg）优先用 Pruned。

import (
	"strings"
	"testing"
)

func TestPruneOldToolResults_KeepsOriginal(t *testing.T) {
	st := newTestStore(t)
	se, err := st.CreateSession("example-35b-v2", "desktop", "", "剪枝保原文")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	orig := strings.Repeat("原文证据", 120) // >200 rune
	if _, err := st.AddMessage(&Message{
		SessionID: se.ID, Role: "tool", Content: orig, ToolName: "zerg",
		Active: true, Timestamp: 1,
	}); err != nil {
		t.Fatalf("写消息失败: %v", err)
	}

	act, err := st.GetActiveMessages(se.ID)
	if err != nil || len(act) != 1 {
		t.Fatalf("读活动消息失败: err=%v n=%d", err, len(act))
	}
	msgs := make([]Message, 0, len(act))
	for _, m := range act {
		msgs = append(msgs, *m)
	}
	if err := st.PruneOldToolResults(se.ID, msgs); err != nil {
		t.Fatalf("剪枝失败: %v", err)
	}

	// ① 原文必须完好（这是本判据的要害）
	list, err := st.ListMessages(se.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("回读失败: err=%v n=%d", err, len(list))
	}
	if list[0].Content != orig {
		t.Fatalf("原文被覆盖了：前 20 字=%q", string([]rune(list[0].Content)[:20]))
	}
	// ② 发送版确实生成了
	if !strings.Contains(list[0].Pruned, "已清空") {
		t.Fatalf("发送版应为占位符，实得 %q", list[0].Pruned)
	}
	// ③ 剪枝后重新读活动消息：扫描列序没错位，且发送版可见
	act2, err := st.GetActiveMessages(se.ID)
	if err != nil || len(act2) != 1 {
		t.Fatalf("剪枝后回读失败: err=%v n=%d", err, len(act2))
	}
	if act2[0].Pruned != list[0].Pruned || act2[0].Content != orig {
		t.Fatalf("扫描列序错位：Content=%q Pruned=%q", act2[0].Content, act2[0].Pruned)
	}
}
