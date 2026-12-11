package api

// chat_inflight_bridge_test.go —— 「对话在飞」计数桥（2026-12-09 · Mr2109 报「对话派活时在飞恒 0」）。
//
// 判据只钉**桥的那一段**：持有新鲜租约 ⇒ ChatTurnSessions 里能看到该会话；释放后 ⇒ 不再出现。
// （按机聚合那层由 handlers 做，依赖 ChatStore 的 machine 字段，单测另走夹具仓成本高，不在本件。）

import "testing"

func TestChatTurnSessions_TracksFreshLease(t *testing.T) {
	const sid = "chat_TEST_INFLIGHT_BRIDGE"

	if _, ok := acquireTurnLease(sid); !ok {
		t.Fatalf("首次取租约应成功（%s）", sid)
	}
	found := false
	for _, s := range ChatTurnSessions() {
		if s == sid {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("持租约期间 ChatTurnSessions 必须列出该会话（否则卡片仍看不到在飞）")
	}

	// 释放后必须消失（否则会永久虚报在飞）
	if l, ok := chatLeases.Load(sid); ok {
		if lease, ok2 := l.(*turnLease); ok2 {
			lease.release()
		}
	}
	for _, s := range ChatTurnSessions() {
		if s == sid {
			t.Fatal("释放租约后不应再出现")
		}
	}
}
