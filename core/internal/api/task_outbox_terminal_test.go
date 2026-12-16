package api

import (
	"os"
	"path/filepath"
	"testing"
)

// 2026-12-13（实测：一条任务发 3 条回执）：只有真终态才写收口回执。
// waiting_retry / stall 是过程态 —— stall 单独放行（停滞提示用它），waiting_retry 一律不写。
func TestOutboxOnlyTerminalStates(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("ZERG_WORK_ROOT", tmp)
	t.Setenv("ZERG_STATE_DIR", filepath.Join(tmp, ".zerg", "state"))

	task := &Task{ID: "task-outbox-probe"}

	writeOutboxEntry(task, "waiting_retry", false, true, nil, nil, "")
	if n := countOutboxFiles(t); n != 0 {
		t.Fatalf("waiting_retry 不该写收口回执，实际写了 %d 条", n)
	}

	writeOutboxEntry(task, "done", true, false, []string{"core/a.go:1"}, nil, "")
	if n := countOutboxFiles(t); n != 1 {
		t.Fatalf("done 应该写一条收口回执，实际 %d 条", n)
	}
}

func countOutboxFiles(t *testing.T) int {
	t.Helper()
	ents, err := os.ReadDir(outboxDir())
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range ents {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".json" {
			n++
		}
	}
	return n
}
