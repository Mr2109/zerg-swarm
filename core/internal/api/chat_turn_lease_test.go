// chat_turns_test.go —— 契约：TurnLeaseSnapshotAt 给 fresh 一条判 running、给 stale（未过 hard）判 stalled。
//
// ★ 判据要点：不靠等真实时钟（太慢且不可控）—— 直接给 turnLease 塞 lastBeat，
// 再给一个绝对 now，让 now - lastBeat 落在不同阈值档位。

package api

import (
	"testing"
	"time"
)

// seedFreshLease —— 造一条「心跳刚过」的租约（现在 - lastBeat = 0，必 fresh）。
func seedFreshLease(t *testing.T, id string, at time.Time) {
	t.Helper()
	l := &turnLease{
		sessionID: id,
		startedAt: at,
	}
	l.lastBeat.Store(at.UnixNano())
	chatLeases.Store(id, l)
	t.Cleanup(func() {
		chatLeases.Delete(id)
	})
}

// seedStaleLease —— 造一条「心跳停在 soft 与 hard 之间」的租约：
// now - lastBeat 超过 soft（不 fresh）但 ≤ hard（未收尸）⇒ 必 stalled。
func seedStaleLease(t *testing.T, id string, at time.Time, idle time.Duration) {
	t.Helper()
	if idle <= leaseSoftWindow() {
		t.Fatalf("测试用 idle=%s 必须 > soft（%s），否则判不到 stalled", idle, leaseSoftWindow())
	}
	if idle > leaseHardWindow() {
		t.Fatalf("测试用 idle=%s 必须 ≤ hard（%s），否则判的是 dead 不是 stalled", idle, leaseHardWindow())
	}
	l := &turnLease{
		sessionID: id,
		startedAt: at.Add(-idle),
	}
	l.lastBeat.Store(at.Add(-idle).UnixNano())
	chatLeases.Store(id, l)
	t.Cleanup(func() {
		chatLeases.Delete(id)
	})
}

// TestTurnLeaseSnapshotShape —— fresh ⇒ running、stale ⇒ stalled（契约钉死）。
func TestTurnLeaseSnapshotShape(t *testing.T) {
	now := time.Now().Truncate(time.Second)

	seedFreshLease(t, "sess-fresh", now)
	seedStaleLease(t, "sess-stale", now, leaseSoftWindow()+(leaseHardWindow()-leaseSoftWindow())/2)

	snap := TurnLeaseSnapshotAt(now)
	if len(snap) != 2 {
		t.Fatalf("应有 2 条租约，实得 %d", len(snap))
	}

	bySession := map[string]string{}
	fieldsOK := true
	for _, row := range snap {
		// 形状契约：四个键都在，且各是预期类型。
		if _, ok := row["session"]; !ok {
			fieldsOK = false
		}
		if _, ok := row["started_at"]; !ok {
			fieldsOK = false
		}
		if _, ok := row["last_beat_s"]; !ok {
			fieldsOK = false
		}
		if _, ok := row["state"]; !ok {
			fieldsOK = false
		}
		if _, ok := row["last_beat_s"].(int); !ok {
			fieldsOK = false
		}
		if s, ok := row["session"].(string); ok {
			if st, ok := row["state"].(string); ok {
				bySession[s] = st
			}
		}
	}
	if !fieldsOK {
		t.Errorf("快照行缺字段或类型不对 —— 契约要求每行都有 {session,started_at,last_beat_s,state}")
	}

	if bySession["sess-fresh"] != "running" {
		t.Errorf("fresh 会话 state = %q，want running", bySession["sess-fresh"])
	}
	if bySession["sess-stale"] != "stalled" {
		t.Errorf("stale 会话 state = %q，want stalled", bySession["sess-stale"])
	}
}
