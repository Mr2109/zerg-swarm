package chat

// chat_step_index_test.go — 压缩·12 方案 B 的**存储面**实测。
//
// 内核（loopcore）负责每完成一条消息就调钩子；钩子把内容写进 messages。
// 这里证明存储面确实记住步骤号、且读回顺序与写入顺序一致（3 步 ⇒ 3 行且顺序对），
// 同时老行（非逐步落库）默认 0 —— 不给旧数据造出假的步骤号。

import (
	"fmt"
	"os"
	"testing"
)

func TestMessageStepIndexRoundTrip(t *testing.T) {
	st := newTestStore(t)
	se, err := st.CreateSession("ornith-1.5-35b", "desktop", "", "逐步落库存储面")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}

	// 3 步 ⇒ 3 行（顺序对；正文原样）
	roles := []string{"assistant", "tool", "assistant"}
	for i := 1; i <= 3; i++ {
		content := fmt.Sprintf("step-%d 原文：<tool_response>rc=0</tool_response>", i)
		if _, err := st.AddMessage(&Message{
			SessionID: se.ID, Role: roles[i-1], Content: content,
			Active: true, StepIndex: i, Timestamp: now(),
		}); err != nil {
			t.Fatalf("写第 %d 步失败: %v", i, err)
		}
	}
	// 一条普通消息（不逐步落库）⇒ 步骤号必须仍是 0
	if _, err := st.AddMessage(&Message{
		SessionID: se.ID, Role: "user", Content: "普通消息", Active: true, Timestamp: now(),
	}); err != nil {
		t.Fatalf("写普通消息失败: %v", err)
	}

	msgs, err := st.ListMessages(se.ID)
	if err != nil {
		t.Fatalf("读消息失败: %v", err)
	}
	if len(msgs) != 4 {
		t.Fatalf("应读回 4 行，实际 %d", len(msgs))
	}
	for i := 0; i < 3; i++ {
		if msgs[i].StepIndex != i+1 {
			t.Fatalf("第 %d 行步骤号应为 %d，实际 %d（顺序/步骤号错）", i, i+1, msgs[i].StepIndex)
		}
		if msgs[i].Role != roles[i] {
			t.Fatalf("第 %d 行角色应为 %s，实际 %s", i, roles[i], msgs[i].Role)
		}
		if want := fmt.Sprintf("step-%d 原文：<tool_response>rc=0</tool_response>", i+1); msgs[i].Content != want {
			t.Fatalf("第 %d 行正文被改过（存储面必须存原文）: %q", i, msgs[i].Content)
		}
	}
	if msgs[3].StepIndex != 0 {
		t.Fatalf("非逐步落库的老行步骤号应为 0，实际 %d", msgs[3].StepIndex)
	}
	t.Logf("实测：3 步 ⇒ %d 行 · step=%d,%d,%d · role=%s,%s,%s（第 4 行普通消息 step=0）",
		3, msgs[0].StepIndex, msgs[1].StepIndex, msgs[2].StepIndex, msgs[0].Role, msgs[1].Role, msgs[2].Role)

	// 发送窗口读面同样带步骤号（压缩边界据此对齐真消息 id）
	act, err := st.GetActiveMessages(se.ID)
	if err != nil {
		t.Fatalf("读活动消息失败: %v", err)
	}
	if len(act) != 4 || act[2].StepIndex != 3 {
		t.Fatalf("GetActiveMessages 步骤号读回不对: %+v", act)
	}
}

// TestStepIndexAddedToOldDB — 老库（无 step_index 列、version 仍是 6）打开时**自动加列**：
// 老行一律 0（不造假日步骤号），新行照常写/读。对应现网 chat.db 的升级路径。
func TestStepIndexAddedToOldDB(t *testing.T) {
	st := newTestStore(t)
	se, err := st.CreateSession("ornith-1.5-35b", "desktop", "", "老库加列")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	if _, err := st.AddMessage(&Message{SessionID: se.ID, Role: "user", Content: "老行", Active: true, Timestamp: now()}); err != nil {
		t.Fatalf("写老行失败: %v", err)
	}

	// 模拟升级前的库：把列去掉
	if _, err := st.db.Exec("ALTER TABLE messages DROP COLUMN step_index"); err != nil {
		t.Fatalf("模拟老库失败: %v", err)
	}
	if st.hasColumn("messages", "step_index") {
		t.Fatalf("模拟不成立：列还在")
	}
	dbPath := os.Getenv("ZERG_CHAT_DB_PATH")
	if err := st.Close(); err != nil {
		t.Fatalf("关库失败: %v", err)
	}

	t.Setenv("ZERG_CHAT_DB_PATH", dbPath)
	st2, err := OpenChatStore()
	if err != nil {
		t.Fatalf("老库重新打开失败（迁移没跑通）: %v", err)
	}
	defer st2.Close()
	if !st2.hasColumn("messages", "step_index") {
		t.Fatalf("老库打开后仍没有 step_index 列（迁移失效）")
	}

	old, err := st2.ListMessages(se.ID)
	if err != nil {
		t.Fatalf("读老行失败: %v", err)
	}
	if len(old) != 1 || old[0].StepIndex != 0 {
		t.Fatalf("老行步骤号必须为 0（不造假），实际 %+v", old)
	}
	id, err := st2.AddMessage(&Message{SessionID: se.ID, Role: "tool", Content: "新行原文", Active: true, StepIndex: 7, Timestamp: now()})
	if err != nil {
		t.Fatalf("加列后写新行失败: %v", err)
	}
	got, err := st2.ListMessagesByID(id)
	if err != nil {
		t.Fatalf("按 id 读回失败（旧 SELECT 少列会在这里炸）: %v", err)
	}
	if len(got) != 1 || got[0].StepIndex != 7 || got[0].Content != "新行原文" {
		t.Fatalf("加列后新行读回不对: %+v", got)
	}
}
