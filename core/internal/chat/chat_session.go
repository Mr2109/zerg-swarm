// chat_session.go — v2.5.7 对话会话 CRUD（借鉴 Hermes sessions 表精简）
// 90 天硬删（chat_lifecycle.go 定时清理）

package chat

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"time"
)

// cryptoRandHex — CSPRNG 随机 hex（P4-32 防预测——OWASP session ID 建议）
func cryptoRandHex(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		// CSPRNG 失败兜底（时间戳+纳秒——非常规路径）
		return fmt.Sprintf("%x", time.Now().UnixNano()%0xffffff)
	}
	return hex.EncodeToString(b)
}

// Session — 会话元数据
type Session struct {
	ID              string  `json:"id"`
	Title           string  `json:"title"`
	Model           string  `json:"model"`
	CreatedAt       float64 `json:"created_at"`
	LastActivityAt  float64 `json:"last_activity_at"`
	MessageCount    int     `json:"message_count"`
	InputTokens     int     `json:"input_tokens"`
	OutputTokens    int     `json:"output_tokens"`
	ReasoningTokens int     `json:"reasoning_tokens"`
	// LastPromptTokens —— 本轮（最近一轮）prompt 用量，覆盖写（不是终身累计）。
	// ★ 2026-11-25（GAP-20261124-04 治本）：与 input_tokens 的"终身累计"区分——
	//   会话级用量累加容易累计过线误判压缩耗尽，故新增本列存「本轮真值」，loopcore 用它触发压缩。
	//   老行/未知为 0（loopcore 走估算）。
	LastPromptTokens int    `json:"last_prompt_tokens"`
	Pinned           bool   `json:"pinned"`
	Archived         bool   `json:"archived"`
	ParentTaskID     string `json:"parent_task_id,omitempty"`
	Source           string `json:"source"`
	ParentSessionID  string `json:"parent_session_id,omitempty"`
	// Machine —— 本会话钉在哪台机器上跑（空 = 不钉，走默认择优）。
	// ★ 2026-10-31 Mr2109 定：对话要能指定设备模型；全局 route pin 一个模型只能钉一台，
	//   会话级这一层才能「A 会话跑 Mr2109、B 会话跑 edge-node」。
	Machine string `json:"machine,omitempty"`
	// Kind —— 会话种类：`main`（主对话，唯一）/ `sub`（子对话，多个）。缺省 `sub`。
	// ★ 2026-11-23 中枢：主对话是脑的壳，只读；子对话是手。全库最多一条 main。
	Kind string `json:"kind,omitempty"`
	// Alias —— 会话别名（从 chat-aliases.json join 而来，非持久列）。
	Alias string `json:"alias,omitempty"`
}

// ErrMainSessionExists —— 已有主对话时再建 main 会话的错误（fail-closed 的具名原因）。
var ErrMainSessionExists = errors.New("chat: 已存在主对话（kind=main 全库最多一条）")

// CreateSession — 新建会话（P4-32: 新格式 ID chat_YYYYMMDD_HHMMSS_6hex——ULID 思想 + CSPRNG 随机后缀）
// source: 会话来源（desktop/cron/agent/api……）; parentSessionID: 压缩分裂谱系/分支父会话
func (s *ChatStore) CreateSession(model, source, parentSessionID, title string) (*Session, error) {
	return s.CreateSessionPinned(model, source, parentSessionID, title, "")
}

// CreateSessionPinned — 与 CreateSession 同语义，外加「钉哪台机」。
// ★ 2026-10-31：单独开一个方法而**不动 CreateSession 的签名** —— 后者有 55 处测试调用，
//
//	改签名会把一整批不相干的判据一起改红；这里只多一个参数、老调用点零改动。
func (s *ChatStore) CreateSessionPinned(model, source, parentSessionID, title, machine string) (*Session, error) {
	return s.CreateSessionKind(model, source, parentSessionID, title, machine, "sub")
}

// CreateSessionKind —— 建会话并指定 kind（闭集 `main`|`sub`，空 = sub）。
//
// ★ 唯一性：`main` 全库最多一条。判在**插入之前**、且查库出错也**不放行**（fail-closed）——
// 宁可建不出，也不许静默建出第二条主对话。
func (s *ChatStore) CreateSessionKind(model, source, parentSessionID, title, machine, kind string) (*Session, error) {
	if kind == "" {
		kind = "sub"
	}
	if kind != "main" && kind != "sub" {
		return nil, fmt.Errorf("chat: 未知会话 kind %q（闭集 main|sub）", kind)
	}
	// ★ 2026-11-24 Mr2109 定（设计-主对话树 v0.3）：主对话**可有多条** —— 每个「方向」一条。
	//   旧口径「全库最多一条 main」已拆掉；父子归属改由 parent_session_id 表达：
	//   main 的 parent 为空，sub 的 parent 必须指向派它的 main（T4 强制）。
	//   历史 ErrMainSessionExists 保留（外部仍 errors.Is 引用它），但不再由条数触发。
	id := NewSessionID()
	t := now()
	_, err := s.db.Exec(
		"INSERT INTO sessions(id, title, model, created_at, last_activity_at, source, parent_session_id, machine, kind) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		id, title, model, t, t, source, parentSessionID, machine, kind,
	)
	if err != nil {
		return nil, fmt.Errorf("chat: failed to create session: %w", err)
	}
	return &Session{ID: id, Title: title, Model: model, CreatedAt: t, LastActivityAt: t, Source: source, ParentSessionID: parentSessionID, Machine: machine, Kind: kind}, nil
}

// NewSessionID — 生成会话 ID（chat_YYYYMMDD_HHMMSS_6hex——CSPRNG 随机后缀防预测）
func NewSessionID() string {
	return fmt.Sprintf("chat_%s_%s", time.Now().Format("20060102_150405"), cryptoRandHex(3))
}

// ListSessions — 会话列表（按活动时间倒序）
func (s *ChatStore) ListSessions(limit int) ([]*Session, error) {
	return s.ListSessionsArchived(limit, 0, false)
}

// ListSessionsArchived — 会话列表；includeArchived=true 时含已归档（session_search browse 模式用）
func (s *ChatStore) ListSessionsArchived(limit int, offset int, includeArchived bool) ([]*Session, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.Query(
		`SELECT id, title, model, created_at, last_activity_at, message_count,
		        input_tokens, output_tokens, reasoning_tokens, pinned, archived,
		        COALESCE(parent_task_id, ''), COALESCE(source, 'desktop'), COALESCE(parent_session_id, ''),
		        COALESCE(machine, ''), COALESCE(kind, 'sub'), last_prompt_tokens
		 FROM sessions WHERE (archived = 0 OR ?) ORDER BY last_activity_at DESC LIMIT ? OFFSET ?`,
		includeArchived, limit, offset,
	)
	if err != nil {
		return nil, fmt.Errorf("chat: failed to list sessions: %w", err)
	}
	defer rows.Close()
	var out []*Session
	for rows.Next() {
		var se Session
		var pinned, archived int
		if err := rows.Scan(&se.ID, &se.Title, &se.Model, &se.CreatedAt, &se.LastActivityAt,
			&se.MessageCount, &se.InputTokens, &se.OutputTokens, &se.ReasoningTokens,
			&pinned, &archived, &se.ParentTaskID, &se.Source, &se.ParentSessionID, &se.Machine, &se.Kind, &se.LastPromptTokens); err != nil {
			return nil, fmt.Errorf("chat: failed to scan sessions: %w", err)
		}
		se.Pinned = pinned == 1
		se.Archived = archived == 1
		out = append(out, &se)
	}
	return out, nil
}

// GetSession — 按 id 取会话
func (s *ChatStore) GetSession(id string) (*Session, error) {
	var se Session
	var pinned, archived int
	err := s.db.QueryRow(
		`SELECT id, title, model, created_at, last_activity_at, message_count,
		        input_tokens, output_tokens, reasoning_tokens, pinned, archived,
		        COALESCE(parent_task_id, ''), COALESCE(source, 'desktop'), COALESCE(parent_session_id, ''),
		        COALESCE(machine, ''), COALESCE(kind, 'sub'), last_prompt_tokens
		 FROM sessions WHERE id = ?`,
		id,
	).Scan(&se.ID, &se.Title, &se.Model, &se.CreatedAt, &se.LastActivityAt,
		&se.MessageCount, &se.InputTokens, &se.OutputTokens, &se.ReasoningTokens,
		&pinned, &archived, &se.ParentTaskID, &se.Source, &se.ParentSessionID, &se.Machine, &se.Kind, &se.LastPromptTokens)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("chat: session not found: %s", id)
	}
	if err != nil {
		return nil, fmt.Errorf("chat: failed to read session: %w", err)
	}
	se.Pinned = pinned == 1
	se.Archived = archived == 1
	return &se, nil
}

// UpdateSessionTitle — 更新会话标题（自动生成/手动改名）
func (s *ChatStore) UpdateSessionTitle(id, title string) error {
	_, err := s.db.Exec("UPDATE sessions SET title = ? WHERE id = ?", title, id)
	if err != nil {
		return fmt.Errorf("chat: failed to update title: %w", err)
	}
	return nil
}

// ErrSessionNotFound — 目标会话不存在（`UPDATE ... WHERE id = ?` 影响 0 行）。
//
// 为什么要有这枚哨兵（2026-11-04）：改前 `UpdateSessionModel` 把 `Exec` 的返回整个丢掉，
// 「会话不存在」与「改成功了」在返回面上**不可区分** ⇒ HTTP 层回 200 `{"ok":true}`，
// 而 sessions 表里一字未改（调用方以为切了模型，实际落空）。
// 有了它，调用方能 `errors.Is` 分出 404 与 500 —— 缺了它，两种失败只能都报 500。
var ErrSessionNotFound = errors.New("chat: session not found")

// UpdateSessionModel — 切换会话模型
//
// 返回：会话不存在 ⇒ 包着 ErrSessionNotFound 的错误（调用方据此回 404）；其余写库错误原样上报。
func (s *ChatStore) UpdateSessionModel(id, model string) error {
	res, err := s.db.Exec("UPDATE sessions SET model = ? WHERE id = ?", model, id)
	if err != nil {
		return fmt.Errorf("chat: failed to update model: %w", err)
	}
	// ★ 口子③（2026-11-04）：`UPDATE ... WHERE id = ?` 命中 0 行**不报错** ——
	//   不读 RowsAffected 就永远发现不了「会话不存在」，只会回一个假的 ok。
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("chat: failed to read affected rows: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("%w: %s", ErrSessionNotFound, id)
	}
	return nil
}

// TouchSession — 会话活动（更新 last_activity_at + 消息计数 + token 累计）
// TouchSession —— 记一次轮的用量。★ 2026-11-25：`last_prompt_tokens` 只在 inputTokens>0 时覆盖写。
// 病态：部分引擎回执只给 total（PromptTokens=0）⇒ 原来会把真值覆盖成 0，
// 压缩判定随即回落"只估历史"，实测出现过 127,022 → 0。
func (s *ChatStore) TouchSession(id string, inputTokens, outputTokens, reasoningTokens int) error {
	_, err := s.db.Exec(
		`UPDATE sessions SET last_activity_at = ?,
		 message_count = message_count + 1,
		 input_tokens = input_tokens + ?,
		 output_tokens = output_tokens + ?,
		 reasoning_tokens = reasoning_tokens + ?,
		 last_prompt_tokens = CASE WHEN ? > 0 THEN ? ELSE last_prompt_tokens END
		 WHERE id = ?`,
		now(), inputTokens, outputTokens, reasoningTokens, inputTokens, inputTokens, id,
	)
	if err != nil {
		return fmt.Errorf("chat: failed to update session activity: %w", err)
	}
	return nil
}

// SetSessionParentTask —— 把会话挂到任务名下（UI 对话树按它查询）。
//
// ★ 2026-11-23（task-1795069760561803000）：`parent_task_id` 列一直在，但**从来没人写** ——
//
//	于是 `/api/tasks/{id}/conversations` 永远返回空树（看着像"没实现"，其实是没接线）。
func (s *ChatStore) SetSessionParentTask(id, taskID string) error {
	_, err := s.db.Exec("UPDATE sessions SET parent_task_id = ? WHERE id = ?", taskID, id)
	return err
}

// GetSessionParentTask —— 读「这条会话属于哪个任务」（`parent_task_id`；空串 = 普通会话）。
//
// ★ 2026-11-26（设计稿 v0.3 §10.6）：`SetSessionParentTask` 一直只有写侧、**没有读侧** ——
// 于是 `ensureChatWorktree` 想知道「我是不是任务里的手」时无从查起，只能一律建 chat 树。
// 补这个 getter 是「任务树归任务、任务内对话共用」片1 的唯一前提：判别 = 读一个已有的值。
// 查不到行（会话不存在）返回空串 + err，由调用侧决定 fail-closed 还是按普通会话走。
func (s *ChatStore) GetSessionParentTask(id string) (string, error) {
	var taskID string
	err := s.db.QueryRow("SELECT COALESCE(parent_task_id, '') FROM sessions WHERE id = ?", id).Scan(&taskID)
	if err != nil {
		return "", err
	}
	return taskID, nil
}

// SetSessionStep —— 标记这条会话是「任务的第几步」（0 = 父会话/普通会话）。
//
// ★ 2026-11-23（task-1795069760561803000）：UI 要能按「父会话 + N 步子会话」显示对话树；
//
//	每步一个新会话（D2/§3.2：同 session 跨步必爆上下文），靠 step_n 排序与折叠。
func (s *ChatStore) SetSessionStep(id string, stepN int) error {
	_, err := s.db.Exec("UPDATE sessions SET step_n = ? WHERE id = ?", stepN, id)
	return err
}

// SetSessionPinned — 固定/取消固定
func (s *ChatStore) SetSessionPinned(id string, pinned bool) error {
	_, err := s.db.Exec("UPDATE sessions SET pinned = ? WHERE id = ?", boolToInt(pinned), id)
	if err != nil {
		return fmt.Errorf("chat: failed to pin session: %w", err)
	}
	return nil
}

// SetArchived — 归档/取消归档会话（P4-33 右键菜单归档——archived=1 列表隐藏）
func (s *ChatStore) SetArchived(id string, archived bool) error {
	v := 0
	if archived {
		v = 1
	}
	_, err := s.db.Exec("UPDATE sessions SET archived = ? WHERE id = ?", v, id)
	if err != nil {
		return fmt.Errorf("chat: failed to archive session: %w", err)
	}
	return nil
}

// ArchiveSession — 归档会话（软删——UI 隐藏）
func (s *ChatStore) ArchiveSession(id string) error {
	_, err := s.db.Exec("UPDATE sessions SET archived = 1 WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("chat: failed to archive session: %w", err)
	}
	return nil
}

// DeleteSession — 硬删会话（含消息 + FTS 索引 + 图片文件）
// v2.5.7 细节补全: 90 天销毁连图片文件一起清（此前只删 DB 行——images/ 留孤儿文件）
func (s *ChatStore) DeleteSession(id string) error {
	// 先收集图片路径（消息删前——image_path 列）
	var imgs []string
	rows, err := s.db.Query("SELECT image_path FROM messages WHERE session_id = ? AND image_path != ''", id)
	if err != nil {
		return fmt.Errorf("chat: failed to query images: %w", err)
	}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			rows.Close()
			return fmt.Errorf("chat: failed to scan images: %w", err)
		}
		imgs = append(imgs, p)
	}
	rows.Close()
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("chat: failed to begin transaction: %w", err)
	}
	defer tx.Rollback()
	// 先删 FTS 索引（按 rowid——消息 id）
	if _, err := tx.Exec(
		`DELETE FROM messages_fts WHERE rowid IN (SELECT id FROM messages WHERE session_id = ?)`,
		id,
	); err != nil {
		return fmt.Errorf("chat: failed to delete FTS index: %w", err)
	}
	if _, err := tx.Exec("DELETE FROM messages WHERE session_id = ?", id); err != nil {
		return fmt.Errorf("chat: failed to delete messages: %w", err)
	}
	if _, err := tx.Exec("DELETE FROM sessions WHERE id = ?", id); err != nil {
		return fmt.Errorf("chat: failed to delete session: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("chat: commit failed: %w", err)
	}
	// 删图片文件（事务外——失败无害——孤儿由下次清理兜底）
	for _, p := range imgs {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			log.Printf("[chat] failed to delete image file %s: %v", p, err)
		}
	}
	return nil
}

// SoftDeleteExpired — 阶段1：过期会话软删（archived=1 + purge_after=now+grace）
// 甲批 T3（2026-09-10）：软删→宽限→级联硬删；幂等（purge_after 非空者不重复处理，用户已归档者不动）
func (s *ChatStore) SoftDeleteExpired(cutoff, purgeAfter float64) (int, error) {
	res, err := s.db.Exec(
		`UPDATE sessions SET archived = 1, purge_after = ?
		 WHERE last_activity_at < ? AND archived = 0 AND purge_after IS NULL`,
		purgeAfter, cutoff,
	)
	if err != nil {
		return 0, fmt.Errorf("chat: failed to soft-delete expired sessions: %w", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// PurgeSoftDeleted — 阶段2：宽限期满 → 级联硬删（消息 + FTS + 图片）；幂等（可重复调用，失败下次重试）
func (s *ChatStore) PurgeSoftDeleted(now float64) (int, error) {
	rows, err := s.db.Query("SELECT id FROM sessions WHERE purge_after IS NOT NULL AND purge_after <= ?", now)
	if err != nil {
		return 0, fmt.Errorf("chat: failed to query sessions pending cleanup: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, fmt.Errorf("chat: failed to scan sessions pending cleanup: %w", err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	done := 0
	for _, id := range ids {
		if err := s.DeleteSession(id); err != nil {
			log.Printf("[chat] cascade hard-delete failed %s (retrying next round): %v", id, err)
			continue
		}
		done++
	}
	return done, nil
}

// CountCleanupPlan — 干跑：统计将软删/将硬删的会话数（不修改数据）
func (s *ChatStore) CountCleanupPlan(cutoff, now float64) (soft, purge int, err error) {
	if err = s.db.QueryRow(
		`SELECT count(*) FROM sessions WHERE last_activity_at < ? AND archived = 0 AND purge_after IS NULL`,
		cutoff).Scan(&soft); err != nil {
		return
	}
	err = s.db.QueryRow(
		`SELECT count(*) FROM sessions WHERE purge_after IS NOT NULL AND purge_after <= ?`, now).Scan(&purge)
	return
}

// DeleteOldSessions — 90 天硬删（last_activity_at < cutoff 的会话）
func (s *ChatStore) DeleteOldSessions(cutoff float64) (int, error) {
	rows, err := s.db.Query("SELECT id FROM sessions WHERE last_activity_at < ?", cutoff)
	if err != nil {
		return 0, fmt.Errorf("chat: failed to query expired sessions: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, fmt.Errorf("chat: failed to scan expired sessions: %w", err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err := s.DeleteSession(id); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

// boolToInt — bool → int
func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// SessionKind —— 该会话的种类（`main`|`sub`，查不到/出错按 `sub`）。中枢 T5：主对话恒只读要用它。
func (s *ChatStore) SessionKind(id string) string {
	var kind string
	if err := s.db.QueryRow("SELECT kind FROM sessions WHERE id = ?", id).Scan(&kind); err != nil || kind == "" {
		return "sub"
	}
	return kind
}
