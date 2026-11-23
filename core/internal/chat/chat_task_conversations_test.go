package chat

import "testing"

// 判据（task-1795069760561803000 · UI 对话树）：
//
//	① 会话必须能挂到任务名下（`parent_task_id` 历史上有列、**从来没人写** ⇒ 树永远空）；
//	② 各步会话记 `step_n`，树按步号升序；
//	③ 别的任务/普通会话不混进来。
func TestListTaskConversations(t *testing.T) {
	st, err := OpenChatStore()
	if err != nil {
		t.Fatalf("打开对话库失败: %v", err)
	}
	taskID := "task-conv-test-" + NewSessionID()

	parent, err := st.CreateSession("m-test", "agent", "", "父会话")
	if err != nil {
		t.Fatalf("建父会话失败: %v", err)
	}
	if err := st.SetSessionParentTask(parent.ID, taskID); err != nil {
		t.Fatalf("挂任务失败: %v", err)
	}

	for _, n := range []int{2, 1} { // 故意乱序建：树必须按 step_n 排序
		se, err := st.CreateSession("m-test", "agent", parent.ID, "步会话")
		if err != nil {
			t.Fatalf("建步会话失败: %v", err)
		}
		if err := st.SetSessionParentTask(se.ID, taskID); err != nil {
			t.Fatalf("挂任务失败: %v", err)
		}
		if err := st.SetSessionStep(se.ID, n); err != nil {
			t.Fatalf("写 step_n 失败: %v", err)
		}
	}

	// 干扰项：另一条任务 + 一条普通会话
	other, _ := st.CreateSession("m-test", "agent", "", "别的任务")
	_ = st.SetSessionParentTask(other.ID, taskID+"-other")
	_, _ = st.CreateSession("m-test", "desktop", "", "普通会话")

	rows, err := st.ListTaskConversations(taskID)
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("应恰有 3 条（父 + 2 步），得到 %d: %+v", len(rows), rows)
	}
	if rows[0].SessionID != parent.ID || rows[0].StepN != 0 {
		t.Fatalf("第一条应是父会话(step_n=0)，得到 %+v", rows[0])
	}
	if rows[1].StepN != 1 || rows[2].StepN != 2 {
		t.Fatalf("步会话应按 step_n 升序，得到 %d,%d", rows[1].StepN, rows[2].StepN)
	}
}
