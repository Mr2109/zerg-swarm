package api

import (
	"os"
	"path/filepath"
	"testing"
)

// TestTaskRunLedger_AppendAndRead —— 账本只认 ok=true 的行；失败行只留痕不顶上「已完成」。
func TestTaskRunLedger_AppendAndRead(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	const tid = "task-test-p08"

	if got := taskRunDoneSteps(tid); len(got) != 0 {
		t.Fatalf("空账本应为空集，实际 %v", got)
	}
	if err := appendTaskRunStep(tid, taskRunRow{Step: 1, OK: true, SHA: "aaaa1111"}); err != nil {
		t.Fatalf("追加第 1 步失败: %v", err)
	}
	if err := appendTaskRunStep(tid, taskRunRow{Step: 2, OK: false, Note: "判据 rc=1"}); err != nil {
		t.Fatalf("追加失败行失败: %v", err)
	}
	if err := appendTaskRunStep(tid, taskRunRow{Step: 3, OK: true}); err != nil {
		t.Fatalf("追加第 3 步失败: %v", err)
	}

	got := taskRunDoneSteps(tid)
	if !got[1] || got[2] || !got[3] {
		t.Fatalf("ok=true 口径错：期望 {1,3}，实际 %v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "runs", tid+".jsonl")); err != nil {
		t.Fatalf("账本文件未落在 <状态>/runs：%v", err)
	}
	if line := taskRunLedgerLine(tid); line != "已记 2 步：1,3" {
		t.Fatalf("摘要行不符：%q", line)
	}
}

// TestResumeStartIdx —— 三种情形：账本救回、降级不跳、全做完。
func TestResumeStartIdx(t *testing.T) {
	steps := []TaskStep{
		{N: 1, Done: true},
		{N: 2, Done: false},                 // 任务账丢了，但账本有
		{N: 3, Done: false, Degraded: true}, // 降级 ⇒ 账本有也不算完
		{N: 4, Done: false},
	}
	// ① 账本救回第 2 步 ⇒ 从第 3 步（index 2）起
	if got := resumeStartIdx(steps, map[int]bool{1: true, 2: true}); got != 2 {
		t.Fatalf("账本救回失败：期望 index 2，实际 %d", got)
	}
	// ② 账本把降级步也标了 ok ⇒ 仍要重跑（降级不算通过）
	if got := resumeStartIdx(steps, map[int]bool{1: true, 2: true, 3: true}); got != 2 {
		t.Fatalf("降级步不该被跳过：期望 index 2，实际 %d", got)
	}
	// ③ 空账本 + 任务账只记了第 1 步 ⇒ 从 index 1 起
	if got := resumeStartIdx(steps, map[int]bool{}); got != 1 {
		t.Fatalf("无账本应从第 2 步起：期望 index 1，实际 %d", got)
	}
	// ④ 全部 done ⇒ 起点 = len
	all := []TaskStep{{N: 1, Done: true}, {N: 2, Done: true}}
	if got := resumeStartIdx(all, nil); got != 2 {
		t.Fatalf("全做完应返回 2，实际 %d", got)
	}
}
