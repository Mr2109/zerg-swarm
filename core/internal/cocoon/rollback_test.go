package cocoon

import (
	"errors"
	"os"
	"strings"
	"testing"
)

// TestProbeFailAutoRollback —— 3c 验收①：probe 失败 ⇒ 自动回滚成功（rolled_back + pre_state）。
func TestProbeFailAutoRollback(t *testing.T) {
	orig := diskFreeBytes
	diskFreeBytes = func(string) (int64, error) { return 10 << 30, nil }
	t.Cleanup(func() { diskFreeBytes = orig })

	appDir := t.TempDir()
	rolled := false
	opts := UpgradeOptions{
		AppDir: appDir, Commit: "abc123", Version: "2.0.0", Actor: "tester", DeploymentID: "dep-r1",
		Probe: func() error { return errors.New("healthz 500") },
		Rollback: func(reason error, ps *PreState) error {
			rolled = true
			if ps == nil || ps.RunID != "dep-r1" {
				return errors.New("pre_state 缺/run_id 不对")
			}
			return nil
		},
	}
	err := RunUpgrade(opts)
	if err == nil {
		t.Fatal("✗ probe 失败应返回 error")
	}
	if !rolled {
		t.Fatal("✗ Rollback 没被调用")
	}
	evs, lerr := LoadEvents(EventsPath(appDir))
	if lerr != nil {
		t.Fatalf("LoadEvents: %v", lerr)
	}
	hasRB := false
	for _, e := range evs {
		if e.Kind == EventRolledBack {
			hasRB = true
		}
	}
	if !hasRB {
		t.Fatalf("✗ 缺 rolled_back 事件: %+v", evs)
	}
	if _, serr := os.Stat(PreStatePath(appDir)); serr != nil {
		t.Fatalf("pre_state.json 未写: %v", serr)
	}
	if _, verr := VerifyEvents(EventsPath(appDir)); verr != nil {
		t.Fatalf("事件链校验失败: %v", verr)
	}
}

// TestRollbackIncompleteUnrecovered —— 3c 验收②③：恢复不全 ⇒ rollback_incomplete + 列出未恢复项 + 非零退出码标记。
func TestRollbackIncompleteUnrecovered(t *testing.T) {
	orig := diskFreeBytes
	diskFreeBytes = func(string) (int64, error) { return 10 << 30, nil }
	t.Cleanup(func() { diskFreeBytes = orig })

	appDir := t.TempDir()
	opts := UpgradeOptions{
		AppDir: appDir, Commit: "abc123", Version: "2.0.0", Actor: "tester", DeploymentID: "dep-r2",
		Probe:       func() error { return errors.New("probe 失败") },
		Rollback:    func(reason error, ps *PreState) error { return errors.New("flip 失败") },
		Unrecovered: []string{"env: DB_URL", "data: sqlite 未恢复"},
	}
	err := RunUpgrade(opts)
	var rie *RollbackIncompleteError
	if !errors.As(err, &rie) {
		t.Fatalf("✗ 期望 RollbackIncompleteError，得 %v", err)
	}
	if len(rie.Unrecovered) < 2 {
		t.Fatalf("✗ 未恢复项不全: %v", rie.Unrecovered)
	}
	if !strings.Contains(err.Error(), "未恢复项") {
		t.Fatalf("✗ 回执未列未恢复项: %s", err.Error())
	}
	evs, _ := LoadEvents(EventsPath(appDir))
	hasInc := false
	for _, e := range evs {
		if e.Kind == EventRollbackIncomplete {
			hasInc = true
		}
	}
	if !hasInc {
		t.Fatal("✗ 缺 rollback_incomplete 事件")
	}
	ps, perr := ReadPreState(appDir)
	if perr != nil {
		t.Fatalf("ReadPreState: %v", perr)
	}
	if ps.ExitCode == 0 {
		t.Fatal("✗ pre_state exit_code 应为非 0（退出码非 0 标记）")
	}
}
