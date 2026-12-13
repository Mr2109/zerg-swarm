package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// 片间注入链路（2026-12-13 Mr2109：注入链路有步间也有**片间**）。
//
//	· 依赖片有完成任务 ⇒ 注入「片→任务→交付件→最后一份交接单」
//	· 依赖片没有完成任务 ⇒ 显式写「没有」（✗ 让模型假设产物存在）
func TestSliceHandoffText(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", tmp)
	t.Setenv("ZERG_TASK_ROOT", filepath.Join(tmp, "zerg-tasks"))

	// 依赖片 B 的一条已完成任务，带交付件与交接单
	doneID := "task-slice-b-done"
	if err := os.MkdirAll(filepath.Join(tmp, "zerg-tasks", doneID), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "zerg-tasks", doneID, "handoff-1.md"),
		[]byte("H1 改动面: core/x.go (+3/-1)\nH2 判据: go build ./... rc=0\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ledger := map[string]any{
		"saved_at": time.Now().Format(time.RFC3339),
		"history": map[string]any{
			doneID: map[string]any{
				"id":             doneID,
				"slice_id":       "slice-B",
				"status":         "done",
				"completed_at":   time.Now().Add(-time.Hour).Format(time.RFC3339),
				"expected_files": []string{"core/x.go"},
			},
		},
		"queue":   []any{},
		"running": map[string]any{},
		"waiting": map[string]any{},
	}
	raw, _ := json.Marshal(ledger)
	if err := os.WriteFile(filepath.Join(statepath.Dir(), "zerg-tasks.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}

	task := &Task{ID: "task-slice-c", SliceID: "slice-C", DependsOn: []string{"slice-B", "slice-Z"}}
	got := sliceHandoffText(task)

	if !strings.Contains(got, "slice-B") || !strings.Contains(got, doneID) {
		t.Fatalf("应注入依赖片与其完成任务，实得：%q", got)
	}
	if !strings.Contains(got, "core/x.go") {
		t.Fatal("应带交付件清单")
	}
	if !strings.Contains(got, "core/x.go (+3/-1)") {
		t.Fatal("应带上一片交接单节选")
	}
	if !strings.Contains(got, "没有已完成任务") {
		t.Fatal("没有完成任务的依赖片必须显式写「没有」，✗ 不能留空让模型猜")
	}

	// 无依赖 ⇒ 不注入
	if s := sliceHandoffText(&Task{ID: "x"}); s != "" {
		t.Fatalf("无依赖不该注入，实得：%q", s)
	}
}
