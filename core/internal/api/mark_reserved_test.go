package api

// mark_reserved_test.go —— MarkTaskReserved（认领 · task next --claim）的准入边界判据件：
// 只认 queued / paused；running / cancelled / done ⇒ error；认领只写 ReservedBy/ReservedAt，
// ✗ 不改 status（七态是主控状态机，running 另有不可取消语义）。

import (
	"testing"
)

// 1) queued ⇒ 可认领：返回 nil error，且 Status 仍为 queued（认领不改态）。
// taskByID —— queue 是堆，拒绝路径可能触发重排 ⇒ 断言必须按 ID 找，不能取 queue[0]
// （2026-12-09：初版取 queue[0]，拒后读到的是别的任务 ⇒ 两条假红）。
func taskByID(s *MasterScheduler, id string) *Task {
	for _, t := range s.queue {
		if t.ID == id {
			return t
		}
	}
	return nil
}

func TestMarkTaskReservedAcceptsQueued(t *testing.T) {
	s := NewMasterScheduler("/bin/echo", 2)
	id := "task-reserved-queued"
	s.queue = append(s.queue, &Task{ID: id, Status: StatusQueued})

	outcome, err := s.MarkTaskReserved(id, "Mr2109")
	if err != nil {
		t.Fatalf("queued 应可认领，实得 error：%v", err)
	}
	if outcome != "reserved" {
		t.Fatalf("应返回 reserved，实得 %q", outcome)
	}
	if s.queue[0].Status != StatusQueued {
		t.Fatalf("认领不得改态，Status 应仍为 queued，实得 %q", s.queue[0].Status)
	}
	if s.queue[0].ReservedBy != "Mr2109" {
		t.Fatalf("ReservedBy 应落 Mr2109，实得 %q", s.queue[0].ReservedBy)
	}
	if s.queue[0].ReservedAt == nil {
		t.Fatal("ReservedAt 应被写入，实得 nil")
	}
}

// 2) cancelled ⇒ 拒：返回 error，且状态与认领格都不得被改。
func TestMarkTaskReservedRejectsCancelled(t *testing.T) {
	s := NewMasterScheduler("/bin/echo", 2)
	id := "task-reserved-cancelled"
	s.queue = append(s.queue, &Task{ID: id, Status: StatusCancelled})

	outcome, err := s.MarkTaskReserved(id, "Mr2109")
	if err == nil {
		t.Fatal("cancelled 应拒，却返回 nil error")
	}
	if outcome != "" {
		t.Fatalf("拒时 outcome 应为空，实得 %q", outcome)
	}
	got := taskByID(s, id)
	if got == nil {
		t.Fatalf("拒后任务不该消失")
	}
	if got.Status != StatusCancelled {
		t.Fatalf("拒后状态不得被改，实得 %q", got.Status)
	}
	if got.ReservedBy != "" {
		t.Fatalf("拒后不得写 ReservedBy，实得 %q", got.ReservedBy)
	}
}

// 3) running ⇒ 拒：返回 error（running 另有不可取消语义，认领不碰它）。
func TestMarkTaskReservedRejectsRunning(t *testing.T) {
	s := NewMasterScheduler("/bin/echo", 2)
	id := "task-reserved-running"
	s.queue = append(s.queue, &Task{ID: id, Status: StatusRunning})

	outcome, err := s.MarkTaskReserved(id, "Mr2109")
	if err == nil {
		t.Fatal("running 应拒，却返回 nil error")
	}
	if outcome != "" {
		t.Fatalf("拒时 outcome 应为空，实得 %q", outcome)
	}
	got := taskByID(s, id)
	if got == nil {
		t.Fatalf("拒后任务不该消失")
	}
	if got.Status != StatusRunning {
		t.Fatalf("拒后状态不得被改，实得 %q", got.Status)
	}
	if got.ReservedBy != "" {
		t.Fatalf("拒后不得写 ReservedBy，实得 %q", got.ReservedBy)
	}
}
