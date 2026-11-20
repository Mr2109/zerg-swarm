package api

import "testing"

// TestStepDoneViaControlPlane —— 步完成走控制面：主控内存即改、证据落库、structure_rev 自增。
func TestStepDoneViaControlPlane(t *testing.T) {
	s := newTestScheduler(t)
	task := &Task{ID: "task-step-done", Steps: []TaskStep{{N: 1, Do: "a"}, {N: 2, Do: "b"}}}
	s.queue = TaskQueue{task}

	st, err := s.MutateTaskStep(task.ID, "done", 2, "", "", "cmd=go build ./... · rc=0 · reading=ok")
	if err != nil {
		t.Fatalf("走控制面标 done 失败：%v", err)
	}
	if !st.Done {
		t.Fatalf("步没被标 done")
	}
	if st.Evidence == "" {
		t.Fatalf("证据没落库")
	}
	if task.Steps[0].Done {
		t.Fatalf("第 1 步不该被连带标 done")
	}
	if task.StructureRev == 0 {
		t.Fatalf("structure_rev 没自增（UI 靠它感知结构变化）")
	}
}

