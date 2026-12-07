package api

// roster_union_test.go —— Q9：设备列表 = 名册 ∪ 心跳（2026-12-07）。
//
// 病灶（Mr2109 报「mini-node-1 没显示在设备列表」）：projectStatusMachines 只投影**上报过的**机 ⇒
// 任何一台掉线/网络被挡都表现为「从列表里消失」，看着像被删了。
// 现场：mini-node-1 的 agentd 活着（/status 200、8 模型 ready），但到主控 <worker-ip>:8580
// 45,121 次心跳失败（macOS 本地网络权限）⇒ 整行不见。

import (
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/store"
)

func TestStatusMachinesIncludeRosterWithoutHeartbeat(t *testing.T) {
	h := &Handlers{DisableFleetPull: true, Config: &config.FleetConfig{Fleet: map[string]config.FleetNode{
		"mini-node-1": {Host: "<worker-ip>", Port: 8101, OS: "macos", Kind: "mini"},
		"pc01":  {Host: "<worker-ip>", Port: 8100, OS: "ubuntu", Kind: "ai"},
	}}}

	// 只有 pc01 上报过
	snaps := map[string]*store.FleetSnapshot{"pc01": {Machine: "pc01", Healthy: true}}
	out := h.projectStatusMachines(snaps)

	pc01, ok := out["pc01"]
	if !ok {
		t.Fatalf("有快照的机必须在表里")
	}
	if pc01.NeverReported {
		t.Fatalf("上报过的机不该标 never_reported")
	}
	m1, ok := out["mini-node-1"]
	if !ok {
		t.Fatalf("名册里有、但没心跳的机必须出现（否则掉线=从列表消失；mini-node-1 现场）")
	}
	if !m1.NeverReported || !m1.Stale {
		t.Fatalf("未上报机应标 never_reported + stale，实得 %+v", m1)
	}
	if m1.FleetSnapshot == nil || m1.Machine != "mini-node-1" {
		t.Fatalf("合成行的 machine 名必须是 mini-node-1")
	}
	// 读数必须留空（✗ 编 0 冒充「空闲」）
	if m1.ActiveRequests != 0 || m1.MemTotalGb != 0 {
		t.Fatalf("未上报机的读数应留空，实得 active=%d mem_total=%v", m1.ActiveRequests, m1.MemTotalGb)
	}
}

// 负控位：Config 为空 ⇒ 只出上报过的机（不凭空造机）。
func TestStatusMachinesNoRosterNoPhantom(t *testing.T) {
	h := &Handlers{DisableFleetPull: true}
	out := h.projectStatusMachines(map[string]*store.FleetSnapshot{"pc01": {Machine: "pc01"}})
	if len(out) != 1 {
		t.Fatalf("没有名册时不该凭空加机，实得 %d 台", len(out))
	}
}
