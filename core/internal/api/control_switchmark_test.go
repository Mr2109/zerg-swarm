// control_switchmark_test.go — 换装标记的打点顺序（2026-12-07 · 治本回归）。
//
// 病（实测）：`markSwitching` 原打在**前置检查之后但仍在若干拒绝路径之前**（退役本机 / 机器不存在）
// ⇒ **未受理**的请求也会把该机标成「换装中」3 分钟：
//
//	· 生产：该机被白挡加锁（409 MACHINE_SWITCHING）；
//	· 测试：全量跑时污染后续 fleet_lock 用例（4 条齐红，单跑却绿）。
//
// 判据（两条，缺一不可）：
//
//	① 被拒的请求（退役本机 local ⇒ 410）⇒ **不许**留下换装标记；
//	② 受理的请求 ⇒ 装载结束后 **必须解除**（不许靠 TTL 兜底）。
//
// 注意：要让请求走到「退役本机」那关，模型必须**在该机上算已部署**（模型检查在更早处）。
//
// 负控（父代）：把 markSwitching 搬回退役检查之前 ⇒ ①必红。
package api

import (
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
)

// zzCfgMulti —— m1 同时在 local 与 fake 上有部署，使「退役本机」路径可被走到。
func zzCfgMulti(host string, port int) *config.FleetConfig {
	return &config.FleetConfig{
		Models: map[string][]config.ModelCandidate{"m1": {{Host: "local"}, {Host: "fake"}}},
		Fleet:  map[string]config.FleetNode{"fake": {Host: host, Port: port}},
	}
}

func TestSwitchingNotMarkedForRejectedLoad(t *testing.T) {
	host, port := zzSubend(t, 200, `{"ok":true,"backend":"fake"}`)
	h := NewControlHandlers("tok", zzCfgMulti(host, port))

	rec := zzPost(h, `{"machine":"local","model":"m1"}`)
	if rec.Code != 410 {
		t.Fatalf("期望 410 MACHINE_RETIRED，实得 %d：%s", rec.Code, rec.Body.String())
	}
	if _, busy := switchingSince("local"); busy {
		t.Fatalf("被拒的请求不该留下「换装中」标记（生产会白挡加锁 3 分钟）：%s", rec.Body.String())
	}
}

func TestSwitchingClearedAfterAcceptedLoad(t *testing.T) {
	host, port := zzSubend(t, 200, `{"ok":true,"backend":"fake"}`)
	h := NewControlHandlers("tok", zzCfg(host, port))

	rec := zzPost(h, `{"machine":"fake","model":"m1"}`)
	if rec.Code != 200 {
		t.Fatalf("受理应 200，实得 %d：%s", rec.Code, rec.Body.String())
	}
	// 装载在后台 goroutine 里结算 ⇒ 给一点时间让它解标记（最多约 500ms）。
	for i := 0; i < 100; i++ {
		if _, busy := switchingSince("fake"); !busy {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("装载结束后仍留着「换装中」标记（会白挡该机 3 分钟）")
}
