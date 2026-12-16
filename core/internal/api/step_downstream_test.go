package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestInvalidateStaleDownstream —— D3 单元口径：只清 N 之后、只清已 done 的步。
func TestInvalidateStaleDownstream(t *testing.T) {
	task := &Task{Steps: []TaskStep{
		{N: 1, Done: true},
		{N: 2, Done: true, Degraded: true},
		{N: 3, Done: true},
		{N: 4}, // 本来就没 done
	}}
	if cleared := invalidateStaleDownstream(task, 2); cleared != 1 {
		t.Fatalf("应只清 1 步（第 3 步）：%d", cleared)
	}
	if !task.Steps[0].Done || !task.Steps[1].Done {
		t.Fatal("N 及之前不得被清")
	}
	if task.Steps[2].Done {
		t.Fatal("第 3 步应被清")
	}
}

// TestRunTaskStepsDownstreamInvalidatedOnHashChange —— 端到端：重跑降级步且产物变了 ⇒ 下游清零。
//
// 场景：第 1 步 degraded（产物 v1）、第 2 步已 done；续跑重跑第 1 步且写出 v2
// ⇒ 第 2 步必须重新跑，不能拿旧产物当已完成。
func TestRunTaskStepsDownstreamInvalidatedOnHashChange(t *testing.T) {
	s := stepLoopFixture(t)
	task := &Task{ID: "task-test-stale", Description: "下游作废", Steps: []TaskStep{
		{N: 1, Kind: "do", Do: "第一步", Check: "test 1 -eq 1", Done: true, Degraded: true},
		{N: 2, Kind: "do", Do: "第二步", Check: "test 1 -eq 1", Done: true},
	}}
	// 先造出 v1 产物并记录基线
	p1 := stepArtifactPath(task.ID, 1)
	if err := os.MkdirAll(filepath.Dir(p1), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p1, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	sha1, _ := stepArtifactSHA(p1)
	task.Steps[0].ArtifactSHA = sha1

	// 重跑：fakeRun 写 v2（内容不同 ⇒ 哈希变）
	kind, _, _, _, _ := s.runTaskSteps(context.Background(), task, fakeRun("v2-完全不同的内容"))
	if kind != "natural" {
		t.Fatalf("两步都应通过：kind=%q stop=%d", kind, task.StopStep)
	}
	if task.Steps[0].ArtifactSHA == sha1 {
		t.Fatal("第 1 步哈希应变（产物确实换了）")
	}
	// 下游被清后又被本次执行重做 ⇒ 仍然是 done，但必须是「重做过」的 done
	if !task.Steps[1].Done {
		t.Fatal("下游应在本轮被重跑并 done")
	}
}

// TestAppendTaskRunFields —— 账本六格真的写进去了（读回 JSONL 检查键在）。
func TestAppendTaskRunFields(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	task := &Task{ID: "task-test-ledger", SliceID: "P6", Attempt: 1,
		DegradedSteps: 2, StopStep: 3, TailDegraded: true,
		Steps: []TaskStep{
			{N: 1, Done: true, Degraded: true},
			{N: 2, Done: true, Degraded: true},
			{N: 3, FailCount: 2, FailKind: "exec"},
		}}
	appendTaskRun(task, "waiting_retry", "partial", false, false, 12)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(tasksWritePath()), "zerg-runs.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"degraded_steps":2`, `"stop_step":3`, `"step_fail_max":2`, `"fail_kind":"exec"`, `"rerun_count":2`, `"tail_degraded":true`} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("账本缺 %s", key)
		}
	}
}
