package api

import (
	"context"
	"testing"
)

// TestAbortTaskSessionsCancelsServerSideTurns —— 缺口「中断必须杀对话轮」的判据。
//
// 病灶（2026-11-21 实测）：`terminate` 只取消了**客户端 ctx**。对话轮真正跑在服务端
// goroutine 里（按 session_id 登记在 chatTurnCancels），客户端断开不会让它停 ⇒
// terminate 之后同一会话还在出第 70 条消息，任务转 paused 后一分钟又新起 5 个会话。
//
// 修法：每步新建会话时 `registerTaskSession(taskID, sid)`；
// terminate / 转 paused / 转 manual_review 时 `abortTaskSessions(taskID)` 逐个 cancel。
func TestAbortTaskSessionsCancelsServerSideTurns(t *testing.T) {
	const tid = "task-abort-test"
	reg := []string{"sess-a", "sess-b", "sess-c"}
	called := map[string]bool{}
	for _, sid := range reg {
		s := sid
		chatTurnCancels.Store(s, context.CancelFunc(func() { called[s] = true }))
		registerTaskSession(tid, s)
	}
	defer func() {
		for _, sid := range reg {
			chatTurnCancels.Delete(sid)
		}
		forgetTaskSessions(tid)
	}()

	if n := abortTaskSessions(tid); n != len(reg) {
		t.Fatalf("应掐断 %d 个在飞会话，实得 %d", len(reg), n)
	}
	for _, sid := range reg {
		if !called[sid] {
			t.Errorf("会话 %s 的 cancel 没被调用 —— 服务端那一轮会继续跑（缺口原形）", sid)
		}
	}

	// 清账后不应再掐（防重复处置/表泄漏）
	forgetTaskSessions(tid)
	if n := abortTaskSessions(tid); n != 0 {
		t.Fatalf("清账后不该再掐到会话，实得 %d", n)
	}
}

// TestRegisterTaskSessionIgnoresEmpty —— 空 id 不许进表（否则会攒一堆垃圾键）。
func TestRegisterTaskSessionIgnoresEmpty(t *testing.T) {
	registerTaskSession("", "sess-x")
	registerTaskSession("task-y", "")
	if n := abortTaskSessions(""); n != 0 {
		t.Fatalf("空 taskID 不该掐到东西，实得 %d", n)
	}
	if n := abortTaskSessions("task-y"); n != 0 {
		t.Fatalf("空 sessionID 不该登记，实得 %d", n)
	}
	forgetTaskSessions("task-y")
}
