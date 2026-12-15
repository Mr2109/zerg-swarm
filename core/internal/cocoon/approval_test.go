package cocoon

import (
	"errors"
	"testing"
)

func approvalTestDisk(t *testing.T) {
	t.Helper()
	orig := diskFreeBytes
	diskFreeBytes = func(string) (int64, error) { return 10 << 30, nil }
	t.Cleanup(func() { diskFreeBytes = orig })
}

// TestApprovalRequiredRejectsRun —— 3b 验收①：无 approved 事件 ⇒ 执行被拒。
func TestApprovalRequiredRejectsRun(t *testing.T) {
	approvalTestDisk(t)
	appDir := t.TempDir()
	evPath := EventsPath(appDir)
	if _, err := RequestUpgrade("demo", "head1", "1.0.1", evPath); err != nil {
		t.Fatalf("RequestUpgrade: %v", err)
	}
	opts := UpgradeOptions{AppDir: appDir, Commit: "head1", Version: "1.0.1", Actor: "tester", RequireApproval: true}
	err := RunUpgrade(opts)
	if !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("✗ 期望 ErrApprovalRequired，得 %v", err)
	}
}

// TestApprovalCommitChangedRejected —— 3b 验收②：批准后改 commit 再执行被拒。
func TestApprovalCommitChangedRejected(t *testing.T) {
	approvalTestDisk(t)
	appDir := t.TempDir()
	evPath := EventsPath(appDir)
	if _, err := RequestUpgrade("demo", "head1", "1.0.1", evPath); err != nil {
		t.Fatalf("RequestUpgrade: %v", err)
	}
	if _, err := ApproveUpgrade(appDir, "Mr2109"); err != nil {
		t.Fatalf("ApproveUpgrade: %v", err)
	}
	if err := CheckUpgradeApproval(appDir, "head1", ""); err != nil {
		t.Fatalf("批准后原 commit 应通过: %v", err)
	}
	if err := CheckUpgradeApproval(appDir, "head2", ""); !errors.Is(err, ErrApprovalMismatch) {
		t.Fatalf("✗ 批准后改 commit 应被拒（ErrApprovalMismatch），得 %v", err)
	}
	opts := UpgradeOptions{AppDir: appDir, Commit: "head2", Version: "1.0.1", Actor: "tester", RequireApproval: true}
	if err := RunUpgrade(opts); !errors.Is(err, ErrApprovalMismatch) {
		t.Fatalf("✗ RunUpgrade 改 commit 应被拒，得 %v", err)
	}
}

// TestApprovalRejectsSelfApproval —— 批准人＝发起人 ⇒ 拒。
func TestApprovalRejectsSelfApproval(t *testing.T) {
	approvalTestDisk(t)
	appDir := t.TempDir()
	evPath := EventsPath(appDir)
	if _, err := RequestUpgrade("demo", "head1", "1.0.1", evPath); err != nil {
		t.Fatalf("RequestUpgrade: %v", err)
	}
	if _, err := ApproveUpgrade(appDir, "zerg"); !errors.Is(err, ErrApprovalMismatch) {
		t.Fatalf("✗ 自己批准应被拒，得 %v", err)
	}
}
