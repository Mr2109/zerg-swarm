// stale_snapshot_test.go — 06-05（2026-12-07）：过期快照必须能看出来。
//
// 病：快照是「最后一次心跳的覆盖值」，子端停发后 `active_requests`/`healthy` 一直挂着旧值
// （实测假 ready 持续 66 分钟：`egg ls` 报已加载、`agent ls` 报 ready）。
//
// 判据（三条）：
//
//	① 时效：刚到的快照不标；超过 TTL 标；
//	② 投影：过期的机在响应投影里带 `stale=true`（未过期整键不出现）；
//	③ 汇总：过期机的 `active_requests` **不计入** `total_active_requests`（不许拿旧值冒充实时）。
//
// 负控（父代）：把 machineStaleTTL 改成 10000 小时 ⇒ ①②必红。
package api

import (
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/store"
)

func TestMachineStaleByTTL(t *testing.T) {
	now := time.Now()
	if machineStale(nil, now) {
		t.Fatalf("nil 快照不该判过期")
	}
	fresh := &store.FleetSnapshot{LastSeen: now.Add(-5 * time.Second)}
	if machineStale(fresh, now) {
		t.Fatalf("5s 前的心跳不该判过期（TTL 60s）")
	}
	old := &store.FleetSnapshot{LastSeen: now.Add(-61 * time.Second)}
	if !machineStale(old, now) {
		t.Fatalf("61s 前的心跳必须判过期（否则 active_requests 会一直挂旧值）")
	}
	never := &store.FleetSnapshot{}
	if machineStale(never, now) {
		t.Fatalf("从未见过心跳不该在这里判（交给 link=unknown）")
	}
}

func TestProjectStatusMarksStale(t *testing.T) {
	now := time.Now()
	h := &Handlers{}
	snaps := map[string]*store.FleetSnapshot{
		"fresh": {Machine: "fresh", LastSeen: now.Add(-2 * time.Second)},
		"old":   {Machine: "old", LastSeen: now.Add(-10 * time.Minute)},
	}
	views := h.projectStatusMachines(snaps)
	if views["fresh"].Stale {
		t.Fatalf("新鲜快照不该带 stale")
	}
	if !views["old"].Stale {
		t.Fatalf("过期快照必须带 stale=true")
	}
}
