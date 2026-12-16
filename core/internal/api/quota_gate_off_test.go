package api

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/quota"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// TestQuotaGateOffWhenNoConfig 钉住 fail-open 契约：无配置 ⇒ quotaGate() 返回 nil。
//
// 受 sync.Once 单例限制，本测试只能验第 1 条（无配置 ⇒ nil）。
// 第 2 条（坏配置 ⇒ 仍 nil）无法在同一测试内复现——sync.Once 已执行，无法重置。
// 第 3 条（quotaWrappedInfer(nil) 不 panic）直接断言。
func TestQuotaGateOffWhenNoConfig(t *testing.T) {
	// --- 判据 1：无配置 ⇒ quotaGate() 返回 nil ---
	tmpDir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", tmpDir)

	s := &MasterScheduler{}
	gate := s.quotaGate()
	if gate != nil {
		t.Fatalf("判据1失败：无配置时 quotaGate() 应返回 nil，实得 %v", gate)
	}

	// --- 判据 2：坏配置 ⇒ 仍 nil（受 sync.Once 限制，无法在同一测试内复现）---
	// 写一个非法配置到临时目录，但 sync.Once 已执行（判据1），无法重新触发。
	// 此处仅验证文件写入本身不 panic，并记录限制。
	badPath := filepath.Join(tmpDir, "quota.yaml")
	if err := os.WriteFile(badPath, []byte("tiers: bogus\n"), 0644); err != nil {
		t.Fatalf("判据2前置：写坏配置失败: %v", err)
	}
	// sync.Once 已执行，quotaGate() 仍返回判据1的 nil（不会重新加载）。
	gate2 := s.quotaGate()
	if gate2 != nil {
		t.Fatalf("判据2（受单例限制，实际验的是 Once 缓存）：应仍为 nil，实得 %v", gate2)
	}
	t.Log("判据2受 sync.Once 限制：无法在同一测试内重新触发加载；仅验证 Once 缓存仍为 nil")

	// --- 判据 3：quotaWrappedInfer(nil) 不 panic，原样返回 nil ---
	// quotaWrappedInfer 接受 *quota.Gate；gate==nil 时应原样返回 nil（不 panic）。
	result := s.quotaWrappedInfer(nil)
	if result != nil {
		t.Fatalf("判据3失败：quotaWrappedInfer(nil) 应返回 nil，实得 %v", result)
	}

	// 确认 statepath 包可引用（编译期锚点）
	_ = statepath.File("quota.yaml")
	_ = quota.Gate{}
}
