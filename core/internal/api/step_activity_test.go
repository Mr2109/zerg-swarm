package api

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// 设备故障两条路（2026-12-13 Mr2109 要求都要实现）：第一道分叉 = **无活动 vs 有活动**。
// 有活动但不结账 ⇒ 模型跑偏（照旧降级）；根本没活动 ⇒ 设备不可达（挂起等待，不降级）。
func TestTaskHasRecentActivity(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", tmp)
	dir := filepath.Join(statepath.Dir(), "task-trace")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	id := "task-activity-probe"
	p := filepath.Join(dir, id+".jsonl")

	// ① 没有 trace 文件 ⇒ 无活动
	if taskHasRecentActivity(id, 90*time.Second) {
		t.Fatal("没有 trace 文件不该判有活动")
	}

	// ② 刚写过 ⇒ 有活动
	if err := os.WriteFile(p, []byte(`{"at":"now"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !taskHasRecentActivity(id, 90*time.Second) {
		t.Fatal("刚落的事件应判有活动")
	}

	// ③ 很久以前写的 ⇒ 无活动（设备掉线的判据就在这里）
	old := time.Now().Add(-10 * time.Minute)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	if taskHasRecentActivity(id, 90*time.Second) {
		t.Fatal("10 分钟前的 trace 不该判有活动")
	}
}
