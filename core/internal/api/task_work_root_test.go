package api

// task_work_root_test.go —— `taskWorkRoot()` 必须认 `ZERG_TASK_ROOT`（2026-12-08 · 实测缺口）。
//
// 病（实测）：本函数此前硬编码 `~/.zerg/state/zerg-tasks`、**不读** `ZERG_TASK_ROOT`，而测试隔离助手
// `isolateTaskRoot`（`master_scheduler_test.go:17`）正是靠 `t.Setenv("ZERG_TASK_ROOT", dir)` 来隔离
// ⇒ 隔离一直没生效：测试跑任务时把工作目录写进**真机** `~/.zerg/state/zerg-tasks`，与真任务互相污染，
// 且这类污染不会让任何用例变红（所以长期没被发现）。同仓 `statepath.TaskRoot()` 读这个变量，两处本该同源。
//
// 牙：设了变量 ⇒ 逐字采用；没设 ⇒ 仍是原来的 `~/.zerg/state/zerg-tasks`（生产落点一字不动）。

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTaskWorkRootHonoursEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_TASK_ROOT", dir)
	if got := taskWorkRoot(); got != dir {
		t.Fatalf("设了 ZERG_TASK_ROOT 就必须逐字采用（测试隔离靠它）：want %q got %q", dir, got)
	}
}

func TestTaskWorkRootDefaultUnchanged(t *testing.T) {
	t.Setenv("ZERG_TASK_ROOT", "")
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("取不到 HOME ⇒ 该判据不适用")
	}
	want := filepath.Join(home, ".zerg", "state", "zerg-tasks")
	if got := taskWorkRoot(); got != want {
		t.Fatalf("缺省落点不许变（生产路径）：want %q got %q", want, got)
	}
}
