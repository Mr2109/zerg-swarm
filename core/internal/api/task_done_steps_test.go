package api

import (
	"strings"
	"testing"
)

// 步闸判据：有步未 done ⇒ 不许结账（钉住 task_done.go:156-159）。

func TestMarkTaskDoneStepsGateRejectsPartialDone(t *testing.T) {
	s := &MasterScheduler{
		queue: TaskQueue{{
			ID:     "t1",
			Status: StatusQueued,
			Steps: []TaskStep{
				{N: 1, Kind: "code", Do: "x", Check: "y", Done: true},
				{N: 2, Kind: "code", Do: "a", Check: "b", Done: false},
			},
		}},
		running: make(map[string]*Task),
		history: make(map[string]*Task),
		waiting: make(map[string]*Task),
	}
	_, err := s.MarkTaskDone("t1", &DoneEvidence{})
	if err == nil {
		t.Fatal("有步未 done 却返回 nil error")
	}
	if !strings.Contains(err.Error(), "有步未 done") {
		t.Fatalf("文案不含「有步未 done」：%v", err)
	}
}

func TestMarkTaskDoneStepsGateAcceptsAllDone(t *testing.T) {
	s := &MasterScheduler{
		queue: TaskQueue{{
			ID:     "t2",
			Status: StatusQueued,
			Steps: []TaskStep{
				{N: 1, Kind: "code", Do: "x", Check: "y", Done: true},
				{N: 2, Kind: "code", Do: "a", Check: "b", Done: true},
			},
		}},
		running: make(map[string]*Task),
		history: make(map[string]*Task),
		waiting: make(map[string]*Task),
	}
	_, err := s.MarkTaskDone("t2", &DoneEvidence{})
	if err != nil {
		t.Fatalf("全部步 done 应返回 nil error，实得：%v", err)
	}
}
