// gpu_projection_test.go —— GAP-20261118-02 的判据（macOS 也照实报 gpu_pct）。
//
// 旧口径：主控投影层按平台把 macOS 的 gpu_pct **整键剔除**，理由「ioreg Device Utilization % 恒 0」。
// 实测（Mr2109 推理期间每 2s 采样）：71% → 53% → 95%，生成结束回 0 ⇒ 该键真实可用。
// 新口径：**只按数据判** —— 有读数就透出，读不到（<0）才不出键。
//
// 判据：
//  1. macOS 机器有读数（42）⇒ 键在、值 42（不再被平台剔除）；
//  2. 任何平台读不到（-1）⇒ 键不出现（✗ 不印假 0、不印 -1）；
//  3. 非 macOS 行为不变（回归）。
package api

import (
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/store"
)

func TestMacOSGpuPctPassesThrough(t *testing.T) {
	h := &Handlers{Config: &config.FleetConfig{
		Fleet: map[string]config.FleetNode{
			"Mr2109": {OS: "macos"},
			"edge-node":   {OS: "ubuntu"},
		},
	}}
	snaps := map[string]*store.FleetSnapshot{
		"Mr2109": {Machine: "Mr2109", GpuPct: 42}, // macOS 有真读数
		"edge-node":   {Machine: "edge-node", GpuPct: -1},   // 读不到
	}

	out := h.projectStatusMachines(snaps)

	if v, ok := out["Mr2109"]; !ok || v.GpuPct == nil {
		t.Fatalf("① macOS 有读数(42) 时 gpu_pct 必须出现，实得 %+v", out["Mr2109"])
	} else if *v.GpuPct != 42 {
		t.Fatalf("① macOS gpu_pct 应为 42，实得 %v", *v.GpuPct)
	}
	if v, ok := out["edge-node"]; !ok {
		t.Fatal("② edge-node 投影缺失")
	} else if v.GpuPct != nil {
		t.Fatalf("② 读不到(-1) 时不许出键，实得 %v", *v.GpuPct)
	}
}

// ③ 非 macOS 有读数 ⇒ 行为与改前一致。
func TestNonMacOSGpuPctUnchanged(t *testing.T) {
	h := &Handlers{Config: &config.FleetConfig{
		Fleet: map[string]config.FleetNode{"edge-node": {OS: "ubuntu"}},
	}}
	out := h.projectStatusMachines(map[string]*store.FleetSnapshot{
		"edge-node": {Machine: "edge-node", GpuPct: 77},
	})
	if v := out["edge-node"]; v == nil || v.GpuPct == nil || *v.GpuPct != 77 {
		t.Fatalf("③ 非 macOS 有读数应原样透出 77，实得 %+v", out["edge-node"])
	}
}
