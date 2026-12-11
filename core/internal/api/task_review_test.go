package api

import (
	"container/heap"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// TestReviewTaskAccept —— 缺口 CAND-20261120-54 判据①：
// manual_review 必须有人工裁定出口：accept ⇒ done + 人签证据（kind=manual）。
//
// 病根：done/cancel/retry 三条路全拒 manual_review ⇒ 人审完没地方落账，任务永远堆着。
func TestReviewTaskAccept(t *testing.T) {
	s := newTestScheduler(t)
	task := &Task{ID: "task-review-ok", Status: StatusManualReview}
	s.history[task.ID] = task

	outcome, err := s.ReviewTask(task.ID, "accept", "人工复验：命令已存在且 sha256 双侧对拍在")
	if err != nil {
		t.Fatalf("accept 应成功：%v", err)
	}
	if outcome != "accepted" {
		t.Fatalf("outcome 应为 accepted，实得 %q", outcome)
	}
	if task.Status != StatusDone {
		t.Fatalf("accept 后应为 done，实得 %q", task.Status)
	}
	if task.DoneEvidence == nil {
		t.Fatal("accept 必须落结账证据（人签）")
	}
	if task.DoneEvidence.Kind != "manual" {
		t.Fatalf("人签的 kind 必须是 manual（✗ 不冒充 judge），实得 %q", task.DoneEvidence.Kind)
	}
	if !strings.Contains(task.DoneEvidence.Anchor, task.ID) {
		t.Fatalf("证据锚必须含任务 id，实得 %q", task.DoneEvidence.Anchor)
	}
	if !strings.Contains(task.DoneEvidence.After.Reading, "人工复验") {
		t.Fatalf("读数应带裁定附注，实得 %q", task.DoneEvidence.After.Reading)
	}
}

// TestReviewTaskReject —— 判据②：reject ⇒ cancelled + closed_reason=obsolete + 备注留档。
func TestReviewTaskReject(t *testing.T) {
	s := newTestScheduler(t)
	task := &Task{ID: "task-review-no", Status: StatusManualReview}
	s.history[task.ID] = task

	outcome, err := s.ReviewTask(task.ID, "reject", "20 天未动、无法证实 ⇒ 撤下")
	if err != nil {
		t.Fatalf("reject 应成功：%v", err)
	}
	if outcome != "rejected" {
		t.Fatalf("outcome 应为 rejected，实得 %q", outcome)
	}
	if task.Status != StatusCancelled {
		t.Fatalf("reject 后应为 cancelled，实得 %q", task.Status)
	}
	if task.ClosedReason != "obsolete" {
		t.Fatalf("closed_reason 应为 obsolete，实得 %q", task.ClosedReason)
	}
	if !strings.Contains(task.ClosedNote, "无法证实") {
		t.Fatalf("裁定附注应进 closed_note，实得 %q", task.ClosedNote)
	}
}

// TestReviewTaskRejectsBadInput —— 判据③：非 manual_review 现态、非法 decision 一律拒。
func TestReviewTaskRejectsBadInput(t *testing.T) {
	s := newTestScheduler(t)
	done := &Task{ID: "task-already-done", Status: StatusDone}
	s.history[done.ID] = done
	if _, err := s.ReviewTask(done.ID, "accept", ""); err == nil {
		t.Fatal("已 done 的任务不该接受人工裁定")
	}
	mr := &Task{ID: "task-bad-decision", Status: StatusManualReview}
	s.history[mr.ID] = mr
	if _, err := s.ReviewTask(mr.ID, "approve", ""); err == nil {
		t.Fatal("decision 只收 accept|reject，approve 应被拒")
	}
}

// TestReviewTaskSurvivesDuplicateCopies —— 判据④（实测故障形状）：
// 人工审件常在 queue 与 history 各有一份；只改一份再保存，保存侧会把另一份的值盖回来
// ⇒ 实测 accept 后 status=done 而 done_evidence 变 null。裁定必须**只留一份**且证据落盘。
func TestReviewTaskSurvivesDuplicateCopies(t *testing.T) {
	s := newTestScheduler(t)
	hist := &Task{ID: "task-dup-1", Status: StatusManualReview}
	dupInQueue := &Task{ID: "task-dup-1", Status: StatusManualReview}
	s.history[hist.ID] = hist
	heapPushForTest(&s.queue, dupInQueue)

	if _, err := s.ReviewTask(hist.ID, "accept", "重复副本也要留证据"); err != nil {
		t.Fatalf("accept 失败：%v", err)
	}
	for _, x := range s.queue {
		if x != nil && x.ID == hist.ID {
			t.Fatal("队列里的副本必须被摘掉（否则保存时覆盖证据）")
		}
	}
	// 从盘上重读：证据必须在
	b, err := os.ReadFile(tasksReadPath())
	if err != nil {
		t.Fatalf("读盘失败：%v", err)
	}
	var saved persistedTasks
	if uerr := json.Unmarshal(b, &saved); uerr != nil {
		t.Fatalf("任务账 JSON 非法：%v", uerr)
	}
	got := saved.History[hist.ID]
	if got == nil {
		t.Fatal("盘上 history 应有这条任务")
	}
	if got.DoneEvidence == nil {
		t.Fatal("盘上 done_evidence 不能是空的（实测故障：被队列副本覆盖成 null）")
	}
	if got.DoneEvidence.Kind != "manual" {
		t.Fatalf("证据 kind 应为 manual，实得 %q", got.DoneEvidence.Kind)
	}
	if got.DoneEvidence.After.Reading == "" {
		t.Fatal("读数三格不许空")
	}
}

// heapPushForTest —— 测试里把任务塞进队列（container/heap 的 Push 需要接口实现）。
func heapPushForTest(q *TaskQueue, t *Task) { heap.Push(q, t) }
