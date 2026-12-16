package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

// TestDeliverableAppFields — 4-2：Task 有 deliverable/apps[] 字段（JSON 可落盘）。
func TestDeliverableAppFields(t *testing.T) {
	task := &Task{ID: "task-test-deliv", Deliverable: []string{"reports/x.md"}, Apps: []string{"roundtable"}}
	b, err := json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"deliverable":["reports/x.md"]`) || !strings.Contains(string(b), `"apps":["roundtable"]`) {
		t.Fatalf("Task JSON 缺 deliverable/apps：%s", b)
	}
}

// TestDeliverableRequestUpgrade — 4-2：产物生成 requested_by=zerg 的待批变更集并落事件。
func TestDeliverableRequestUpgrade(t *testing.T) {
	dir := t.TempDir()
	ev := filepath.Join(dir, "events.jsonl")
	cs, err := cocoon.RequestUpgrade("roundtable", "abc1234", "v1.0.0", ev)
	if err != nil {
		t.Fatalf("RequestUpgrade: %v", err)
	}
	if cs.RequestedBy != "zerg" || cs.Status != "pending" || cs.AppID != "roundtable" {
		t.Fatalf("ChangeSet 不符：%+v", cs)
	}
	raw, err := os.ReadFile(ev)
	if err != nil {
		t.Fatalf("events.jsonl 未落盘：%v", err)
	}
	if !strings.Contains(string(raw), "deploy_requested") {
		t.Fatalf("事件缺 deploy_requested：%s", raw)
	}
}
