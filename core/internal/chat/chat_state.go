package chat

// chat_state.go —— 子对话状态/事件/回执的**接口契约**（设计 v0.5 二）。
//
// 签名与语义定死。实现见 chat_store.go：状态列写入、事件追加（事务级 seq）、
// 回执查询都走 ChatStore 的 SQLite 方法。

// RunState —— 单条子对话的运行时状态快照（投影层读它）。
type RunState struct {
	Status       string  `json:"status"`
	Verdict      string  `json:"verdict,omitempty"`
	FinishedAt   float64 `json:"finished_at,omitempty"`
	HeartbeatAt  float64 `json:"heartbeat_at,omitempty"`
	FirstTokenAt float64 `json:"first_token_at,omitempty"`
	ProgressAt   float64 `json:"progress_at,omitempty"`
}

// 状态闭集（与 v0.5 一一对应；新增必须同步设计稿，否则判据会漏）。
const (
	StateIdle        = "idle"
	StateRunning     = "running"
	StateResuming    = "resuming"
	StateNeedsYou    = "needs_you"
	StateDone        = "done"
	StateFailed      = "failed"
	StateStuck       = "stuck"
	StateStalled     = "stalled"
	StateInterrupted = "interrupted"
)

// 交付判（v0.5 六）：verdict 只这三个 + 空。
const (
	VerdictDelivered = "delivered"
	VerdictNoWrite   = "no_write"
	VerdictFailed    = "failed"
)

// SessionEvent —— append-only 事件（v0.5 四）。
type SessionEvent struct {
	SessionID string  `json:"session_id"`
	Seq       int64   `json:"seq"`
	Kind      string  `json:"kind"`
	Payload   string  `json:"payload,omitempty"`
	CreatedAt float64 `json:"created_at"`
}

// 事件 kind 闭集。
const (
	EventTurnStart    = "turn_start"
	EventTurnEnd      = "turn_end"      // payload: reason
	EventDelivery     = "delivery"      // payload: verdict
	EventToolError    = "tool_error"    // payload: kind
	EventProgress     = "progress"      // payload: 进展种类
	EventNeed         = "need"          // payload: 问题
	EventChildSettled = "child_settled" // payload: child_id,status,verdict
	EventAlert        = "alert"         // payload: kind（stuck/stalled）
)

// ChildReceipt —— 父会话看到的「一路子对话回执」（v0.5 五）。
type ChildReceipt struct {
	ChildID   string  `json:"child_id"`
	Title     string  `json:"title"`
	Status    string  `json:"status"`
	Verdict   string  `json:"verdict,omitempty"`
	OneLine   string  `json:"one_line,omitempty"`
	UpdatedAt float64 `json:"updated_at"`
}

// ── 契约：状态写入 ────────────────────────────────────────────

// MarkRunning 置 running 并刷新活动时间（turn 拿到租约后调用）。
func (s *ChatStore) MarkRunning(sessionID string) error { return s.stateStub("MarkRunning", sessionID) }

// MarkSettled 收口：写 status + verdict + finished_at。
func (s *ChatStore) MarkSettled(sessionID, status, verdict string) error {
	return s.stateStub("MarkSettled", sessionID)
}

// TouchFirstToken 首包到达（用于 90s 首包超时判据）。
func (s *ChatStore) TouchFirstToken(sessionID string) error {
	return s.stateStub("TouchFirstToken", sessionID)
}

// TouchHeartbeat 流内 token / tool_ping（stuck 判据）。
func (s *ChatStore) TouchHeartbeat(sessionID string) error {
	return s.stateStub("TouchHeartbeat", sessionID)
}

// NoteProgress 标记一轮有进展（progress_at 刷新，供 stalled 连计）。
func (s *ChatStore) NoteProgress(sessionID, kind string) error {
	return s.stateStub("NoteProgress", sessionID)
}

// GetRunState 取单条子对话运行时快照；不存在返回空 RunState + nil。
func (s *ChatStore) GetRunState(sessionID string) (RunState, error) {
	return RunState{}, s.stateStub("GetRunState", sessionID)
}

// ── 契约：事件 ────────────────────────────────────────────────

// AppendEvent 追加事件；seq 在事务内取 MAX(seq)+1（事务级串行）。
func (s *ChatStore) AppendEvent(sessionID, kind, payload string) (int64, error) {
	return 0, s.stateStub("AppendEvent", sessionID)
}

// EventsSince 断点续读：返回 seq>since 的事件 + 本次快照 seq。
// snapshot_seq = 本次读到的最大 seq；下轮从该值续。
func (s *ChatStore) EventsSince(sessionID string, since int64) ([]SessionEvent, int64, error) {
	return nil, 0, s.stateStub("EventsSince", sessionID)
}

// ── 契约：回执（父会话）───────────────────────────────────────

// UnackedChildren 父会话的**未读**子对话回执（>20 路时由调用方折叠）。
func (s *ChatStore) UnackedChildren(mainID string) ([]ChildReceipt, error) {
	return nil, s.stateStub("UnackedChildren", mainID)
}

// AckChild 销账（只由结案/重派/放弃触发，不认 chat show）。
func (s *ChatStore) AckChild(childID string) error { return s.stateStub("AckChild", childID) }

// stateStub —— 桩期统一出口。★ 实现落地时必须删掉本函数与全部调用。
//
// ★ 2026-11-24 教训：某一路把方法写成「转调 setStatus/appendEventTx 等小写 helper」，
//
//	而 helper 一个都没写 ⇒ 整包编不过（s.setStatus undefined × 7）。填实现时每一格都要真写 SQL。
func (s *ChatStore) stateStub(method, id string) error {
	_ = method
	_ = id
	return nil
}
