package api

import (
	"testing"
	"time"
)

// TestTurnLeaseCompactingState —— `chat turns` 必须把「正在压缩」与「真卡死」分开报（GAP-20261125-02）。
//
// 病灶：压缩是一次性 apply，期间不发轮内事件 ⇒ 心跳停摆 ⇒ 旧快照把两种情况都报 `stalled`（「停滞」）。
// 判据（三格）：
//
//	· 心跳停摆 + 未标压缩 ⇒ `stalled`（原行为不变）
//	· 心跳停摆 + 已标压缩 ⇒ `compacting`（新态），且 `compacting=true`
//	· 心跳新鲜（未停摆）⇒ 永远是 `running`，压缩标不许把它压成别的
func TestTurnLeaseCompactingState(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	stale := leaseSoftWindow() + (leaseHardWindow()-leaseSoftWindow())/2

	seedStaleLease(t, "sess-stalled", now, stale)
	seedStaleLease(t, "sess-compacting", now, stale)
	seedFreshLease(t, "sess-fresh", now)

	MarkSessionCompacting("sess-compacting", true)
	MarkSessionCompacting("sess-fresh", true) // 心跳新鲜 ⇒ 不许被压成 compacting

	defer func() {
		MarkSessionCompacting("sess-compacting", false)
		MarkSessionCompacting("sess-fresh", false)
	}()

	snap := TurnLeaseSnapshotAt(now)
	state := map[string]string{}
	flag := map[string]bool{}
	for _, row := range snap {
		s, _ := row["session"].(string)
		st, _ := row["state"].(string)
		f, _ := row["compacting"].(bool)
		state[s], flag[s] = st, f
	}

	if got := state["sess-stalled"]; got != "stalled" {
		t.Fatalf("未标压缩的停摆轮应仍是 stalled，实得 %q", got)
	}
	if got := state["sess-compacting"]; got != "compacting" {
		t.Fatalf("标了压缩的停摆轮应报 compacting，实得 %q", got)
	}
	if !flag["sess-compacting"] {
		t.Fatal("compacting 字段应为 true（前端/JSON 读这一格）")
	}
	if got := state["sess-fresh"]; got != "running" {
		t.Fatalf("心跳新鲜时永远是 running，实得 %q", got)
	}

	// 清标后必须回到 stalled（否则「压缩中」会永久粘住）
	MarkSessionCompacting("sess-compacting", false)
	for _, row := range TurnLeaseSnapshotAt(now) {
		if s, _ := row["session"].(string); s == "sess-compacting" {
			if st, _ := row["state"].(string); st != "stalled" {
				t.Fatalf("清标后应回 stalled，实得 %q", st)
			}
		}
	}
}
