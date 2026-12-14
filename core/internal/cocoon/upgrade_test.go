package cocoon

import (
	"os"
	"path/filepath"
	"testing"
)

// ── TestRunUpgradeSixSteps ────────────────────────────────────────────

func TestRunUpgradeSixSteps(t *testing.T) {
	appDir := t.TempDir()
	// 确保 diskFreeBytes 不会拒（用大值绕过）。
	origDisk := diskFreeBytes
	diskFreeBytes = func(path string) (int64, error) { return 10 << 30, nil }
	defer func() { diskFreeBytes = origDisk }()

	opts := UpgradeOptions{
		AppDir:       appDir,
		Commit:       "abc123",
		Version:      "2.0.0",
		Actor:        "test",
		DeploymentID: "dep-1",
	}

	if err := RunUpgrade(opts); err != nil {
		t.Fatalf("RunUpgrade: %v", err)
	}

	evPath := EventsPath(appDir)
	count, err := VerifyEvents(evPath)
	if err != nil {
		t.Fatalf("VerifyEvents: %v", err)
	}
	if count != 6 {
		t.Fatalf("✗ 期望 6 条事件，得到 %d", count)
	}

	// 逐条核对 kind 顺序。
	expectedKinds := []AppEventKind{
		EventDeployRequested, EventStarted, EventProbed,
		EventSwapped, EventDrained, EventStopped,
	}
	evs, err := LoadEvents(evPath)
	if err != nil {
		t.Fatalf("LoadEvents: %v", err)
	}
	for i, ev := range evs {
		if ev.Kind != expectedKinds[i] {
			t.Fatalf("✗ 第 %d 条 kind=%q，期望 %q", i+1, ev.Kind, expectedKinds[i])
		}
	}
}

// ── TestPrecheckDiskInsufficient ──────────────────────────────────────

func TestPrecheckDiskInsufficient(t *testing.T) {
	appDir := t.TempDir()

	origDisk := diskFreeBytes
	diskFreeBytes = func(path string) (int64, error) { return 100, nil }
	defer func() { diskFreeBytes = origDisk }()

	errs := Precheck(appDir, "2.0.0")
	if len(errs) == 0 {
		t.Fatalf("✗ 磁盘不足时 Precheck 没拒绝")
	}
	if len(errs) != 1 {
		t.Fatalf("✗ 期望恰好 1 条错误（磁盘），得到 %d", len(errs))
	}
	t.Logf("✓ 磁盘拒绝：%v", errs[0])
}

// ── TestPrecheckMigrationsNoSnapshot ──────────────────────────────────

func TestPrecheckMigrationsNoSnapshot(t *testing.T) {
	appDir := t.TempDir()

	// 造 migrations/ 目录（无 snapshot/）。
	if err := os.MkdirAll(filepath.Join(appDir, "migrations"), 0o755); err != nil {
		t.Fatalf("mkdir migrations: %v", err)
	}

	origDisk := diskFreeBytes
	diskFreeBytes = func(path string) (int64, error) { return 10 << 30, nil }
	defer func() { diskFreeBytes = origDisk }()

	errs := Precheck(appDir, "2.0.0")
	if len(errs) == 0 {
		t.Fatalf("✗ 有 migrations/ 无 snapshot/ 时 Precheck 没拒绝")
	}
	if len(errs) != 1 {
		t.Fatalf("✗ 期望恰好 1 条错误（快照），得到 %d", len(errs))
	}
	t.Logf("✓ 快照拒绝：%v", errs[0])

	// 补上 snapshot/ 再跑一次 ⇒ 应通过（0 错误）。
	if err := os.MkdirAll(filepath.Join(appDir, "snapshot"), 0o755); err != nil {
		t.Fatalf("mkdir snapshot: %v", err)
	}
	errs2 := Precheck(appDir, "2.0.0")
	if len(errs2) != 0 {
		t.Fatalf("✗ 补齐 snapshot/ 后仍拒绝：%v", errs2)
	}
}
