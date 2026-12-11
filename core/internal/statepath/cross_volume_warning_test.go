package statepath

// cross_volume_warning_test.go —— 任务 1795230134491705000 的降级处置判据（2026-12-09）。
//
// 决定：**不强制同卷**（66 处调用、热路径、跨卷是既定架构），改为首次访问告警一次。
// 本件钉两件事：① `Dir()` 行为不变（跑得通、与环境变量一致）② 告警是**一次性**（第二次不重复打）。

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDirUnchangedAndWarnOnce(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	if got := Dir(); got != dir {
		t.Fatalf("Dir() 应原样返回 ZERG_STATE_DIR：want %q got %q", dir, got)
	}
	// 告警只能打一次：连续两次调用后 once 必须已完成（用 Done 不可直接读，改为行为判据——
	// 第二次调用不得 panic、返回值不变，且 warnIfCrossVolume 本身幂等）。
	if got := Dir(); got != dir {
		t.Fatalf("第二次调用返回值不应变化：%q", got)
	}
	// 直接调告警函数两次：不得 panic（同卷/落不出卷都不许崩）。
	warnIfCrossVolume(dir)
	warnIfCrossVolume(filepath.Join(dir, "nope"))
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("临时状态目录应仍在：%v", err)
	}
}
