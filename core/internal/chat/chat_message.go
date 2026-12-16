// chat_message.go — v2.5.7 对话消息读写（借鉴 Hermes messages 表精简）
// 字段: role/content/reasoning（思考分离）/tool_calls/token_count/active/compacted

package chat

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"
)

// Message — 对话消息
type Message struct {
	ID        int64  `json:"id"`
	SessionID string `json:"session_id"`
	Role      string `json:"role"` // user / assistant / tool / system
	Content   string `json:"content"`
	Pruned    string `json:"pruned_content,omitempty"`
	Reasoning string `json:"reasoning,omitempty"`  // 思考内容（独立显示——Hermes 式）
	ToolCalls string `json:"tool_calls,omitempty"` // JSON 数组（工具调用）
	ToolName  string `json:"tool_name,omitempty"`  // 工具消息的工具名
	// ★ 2026-11-07（GAP-20261107-12）：tool 消息 ↔ assistant 调用的**配对 id**。
	//   过去只写在内存（loopcore 的 Meta["tool_call_id"]），落库适配层把它整袋丢了 ⇒ 历史重装时
	//   assistant 侧没有 tool_calls、tool 侧没有 id，工具结果变成「孤儿」，只能靠 SanitizeMessages
	//   按相邻条数猜配对；模型因此看不到稳定配对、退化成反复重读。与 ToolCalls 同一批补记账。
	ToolCallID string `json:"tool_call_id,omitempty"`
	Model      string `json:"model,omitempty"`
	TokenCount int    `json:"token_count"`
	Active     bool   `json:"active"`               // 上下文窗口内（Hermes 式）
	Compacted  bool   `json:"compacted"`            // 压缩摘要标记
	ImagePath  string `json:"image_path,omitempty"` // D3 多模态：图片文件路径
	StepIndex  int    `json:"step_index,omitempty"` // 压缩·12 方案 B：逐步落库步骤号（1 起、一条消息一步；0 = 非逐步）
	// ★ 压缩·01（2026-11-05）：坏格式轮标记（"bad_tool_round" / 空）。**只标不删** —— content 原文一字不动；
	//   这一列只给取证面与发送面「该剥哪条」提供机读依据，不参与轮次/预算/压缩任何控制流。
	Suspect    string  `json:"suspect,omitempty"`
	suspectWhy string  // 未导出：🧹 日志的原因串（不入库、不出 JSON）
	Timestamp  float64 `json:"timestamp"`
}

// AddMessage — 追加消息（事务写——崩溃恢复）
func (s *ChatStore) AddMessage(m *Message) (int64, error) {
	// ★ 压缩·01（2026-11-05）：坏格式轮**入库前就地处置 = 标记**（不是不入库）。
	//   为什么标而不拦：① 硬约束「chat.db 原文永远保留、只标不删」—— 那一轮正文里有进程叙述/结论，
	//   不入库就同时丢掉上下文与唯一的取证原样；② 标记是机读依据（谁被剥、剥了几条、哪一版回归），
	//   不入库则「模型当时到底吐了什么」永久消失。③ 标记列不参与任何控制流 ⇒ 轮次/预算/阈值一字未改。
	if m.Role == "assistant" && m.Suspect == "" {
		if bad, why := IsBadToolRound(m.Content, m.ToolCalls); bad {
			m.Suspect, m.suspectWhy = SuspectBadToolRound, why
		}
	}
	res, err := s.db.Exec(
		`INSERT INTO messages(session_id, role, content, reasoning, tool_calls, tool_name, tool_call_id,
		 model, token_count, active, compacted, image_path, timestamp, step_index, suspect, bytes)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.SessionID, m.Role, m.Content, m.Reasoning, m.ToolCalls, m.ToolName, m.ToolCallID,
		m.Model, m.TokenCount, boolToInt(m.Active), boolToInt(m.Compacted), m.ImagePath, m.Timestamp, m.StepIndex, m.Suspect,
		len([]byte(m.Content)), // ★ 2026-12-09（S9）：段字节落库 —— 与 PromptSegmentObs.Bytes 同口径
	)
	if err != nil {
		return 0, fmt.Errorf("chat: 写消息失败: %w", err)
	}
	id, _ := res.LastInsertId()
	// ★ 压缩·01：坏格式轮落库 ⇒ 一行清理日志。**N 的口径** = 本条在该会话里是第几条 assistant 消息
	//   （= 用户看到的「第几轮」）。不用 messages.step_index：整轮批量落库路径上它恒为 0，拿不到真轮次。
	//   「已清理」= 已标记 + 发送面已剥（原文仍在库），不是删除。
	if m.Suspect == SuspectBadToolRound {
		log.Printf("🧹 坏格式轮已清理 %s · 第 %d 轮 · 因 %s", m.SessionID, s.assistantOrdinal(m.SessionID, id), m.suspectWhy)
	}
	// FTS5 索引同步（应用层管理——触发器在 modernc 不稳）
	if m.Content != "" {
		_, _ = s.db.Exec("INSERT INTO messages_fts(rowid, content) VALUES (?, ?)", id, m.Content)
	}
	// 更新会话活动
	_ = s.TouchSession(m.SessionID, 0, 0, 0)
	// ★ L9 回顾接线：user 消息**落库成功后**判一次计数触发（本函数是单条 Exec，无显式事务 ⇒ 不在事务内起 goroutine）。
	//   口径与上限都在 chat_refine_wire.go 的 maybeRefineAfterUserTurn 里写死（轮数省略摘要行；正文取尾部）。
	//   这一步加了 recover 且只做一次 COUNT + 抢单飞，重活全在后台 goroutine —— 不阻塞写入、不影响返回的 id。
	if m.Role == "user" {
		s.maybeRefineAfterUserTurn(m)
	}
	return id, nil
}

// ListMessages — 会话消息（时间正序——完整历史）
func (s *ChatStore) ListMessages(sessionID string) ([]*Message, error) {
	rows, err := s.db.Query(
		`SELECT id, session_id, role, content, COALESCE(pruned_content, ''), COALESCE(reasoning, ''), COALESCE(tool_calls, ''),
		        COALESCE(tool_name, ''), COALESCE(tool_call_id, ''), COALESCE(model, ''), token_count, active, compacted,
		        COALESCE(image_path, ''), timestamp, step_index
		 FROM messages WHERE session_id = ? ORDER BY timestamp, id`,
		sessionID,
	)
	if err != nil {
		return nil, fmt.Errorf("chat: 读消息失败: %w", err)
	}
	defer rows.Close()
	return scanMessages(rows)
}

// scanMessages — 公共消息行扫描（ListMessages/ListMessagesByID 共用）
func scanMessages(rows *sql.Rows) ([]*Message, error) {
	var out []*Message
	for rows.Next() {
		var m Message
		var active, compacted int
		if err := rows.Scan(&m.ID, &m.SessionID, &m.Role, &m.Content, &m.Pruned, &m.Reasoning, &m.ToolCalls,
			&m.ToolName, &m.ToolCallID, &m.Model, &m.TokenCount, &active, &compacted, &m.ImagePath, &m.Timestamp, &m.StepIndex); err != nil {
			return nil, fmt.Errorf("chat: 消息扫描失败: %w", err)
		}
		m.Active = active == 1
		m.Compacted = compacted == 1
		out = append(out, &m)
	}
	return out, nil
}

// ListMessagesByID — 按消息 id 查（P0 编辑反查 session——单条）
func (s *ChatStore) ListMessagesByID(id int64) ([]*Message, error) {
	rows, err := s.db.Query(
		`SELECT id, session_id, role, content, COALESCE(pruned_content, ''), COALESCE(reasoning, ''), COALESCE(tool_calls, ''),
		        COALESCE(tool_name, ''), COALESCE(tool_call_id, ''), COALESCE(model, ''), token_count, active, compacted,
		        COALESCE(image_path, ''), timestamp, step_index
		 FROM messages WHERE id = ? LIMIT 1`, id)
	if err != nil {
		return nil, fmt.Errorf("chat: 查消息失败: %w", err)
	}
	defer rows.Close()
	return scanMessages(rows)
}

// GetActiveMessages — 上下文窗口内消息（active=1——压缩后旧消息被标记 inactive）
func (s *ChatStore) GetActiveMessages(sessionID string) ([]*Message, error) {
	rows, err := s.db.Query(
		`SELECT id, session_id, role, content, COALESCE(pruned_content, ''), COALESCE(reasoning, ''), COALESCE(tool_calls, ''),
		        COALESCE(tool_name, ''), COALESCE(tool_call_id, ''), COALESCE(model, ''), token_count, active, compacted,
		        COALESCE(image_path, ''), timestamp, step_index, COALESCE(suspect, '')
		 FROM messages WHERE session_id = ? AND active = 1 ORDER BY timestamp, id`,
		sessionID,
	)
	if err != nil {
		return nil, fmt.Errorf("chat: 读活动消息失败: %w", err)
	}
	defer rows.Close()
	var out []*Message
	for rows.Next() {
		var m Message
		var active, compacted int
		// #08（2026-11-05）：带出 suspect —— 发送面据此把 summary_injection 摘要降级为引用块。
		if err := rows.Scan(&m.ID, &m.SessionID, &m.Role, &m.Content, &m.Pruned, &m.Reasoning, &m.ToolCalls,
			&m.ToolName, &m.ToolCallID, &m.Model, &m.TokenCount, &active, &compacted, &m.ImagePath, &m.Timestamp, &m.StepIndex, &m.Suspect); err != nil {
			return nil, fmt.Errorf("chat: 消息扫描失败: %w", err)
		}
		m.Active = active == 1
		m.Compacted = compacted == 1
		out = append(out, &m)
	}
	// ★ 压缩·06：发送面只留**最新一份**摘要 —— 历史遗留的多条 active 摘要不再一起发给模型
	//   （写侧 MarkOldSummariesCompacted 已拦一道；这里是读侧硬保证，老库/并发写也盖得住）。
	out = newestSummaryOnly(out)
	return out, nil
}

// MarkInactive — 标记旧消息 inactive（压缩时——保护最近 N 条）
func (s *ChatStore) MarkInactive(sessionID string, keepLatest int) (int, error) {
	// 找最新 keepLatest 条之外的 id
	rows, err := s.db.Query(
		`SELECT id FROM messages WHERE session_id = ? AND active = 1
		 ORDER BY timestamp DESC, id DESC LIMIT -1 OFFSET ?`,
		sessionID, keepLatest,
	)
	if err != nil {
		return 0, fmt.Errorf("chat: 查旧消息失败: %w", err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, fmt.Errorf("chat: 扫旧消息失败: %w", err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if _, err := s.db.Exec("UPDATE messages SET active = 0 WHERE id = ?", id); err != nil {
			return 0, fmt.Errorf("chat: 标记失败: %w", err)
		}
	}
	return len(ids), nil
}

// InsertSummary — 插入压缩摘要（compacted=1——窗口头部）
func (s *ChatStore) InsertSummary(sessionID, summary string, timestamp float64) (int64, error) {
	res, err := s.db.Exec(
		`INSERT INTO messages(session_id, role, content, active, compacted, timestamp, bytes)
		 VALUES (?, 'system', ?, 1, 1, ?, ?)`,
		sessionID, summary, timestamp, len([]byte(summary)),
	)
	if err != nil {
		return 0, fmt.Errorf("chat: 写摘要失败: %w", err)
	}
	return res.LastInsertId()
}

// DeleteMessage — 删单条消息（推理失败回滚用——含 FTS 索引）
func (s *ChatStore) DeleteMessage(sessionID string, id int64) error {
	if _, err := s.db.Exec("DELETE FROM messages_fts WHERE rowid = ?", id); err != nil {
		return fmt.Errorf("chat: 删 FTS 索引失败: %w", err)
	}
	if _, err := s.db.Exec("DELETE FROM messages WHERE id = ? AND session_id = ?", id, sessionID); err != nil {
		return fmt.Errorf("chat: 删消息失败: %w", err)
	}
	return nil
}

// UpdateMessageContent — 更新消息内容（P0 点击编辑——Hermes user-edit 借鉴——含 FTS 同步）
//
// ★ 压缩·03 铁规下**唯一**允许改写 messages.content 的入口，且只碰 role='user' 的行：
// 这是「用户改写自己那句话」，不是卸载 / 降级 / 裁剪。因此它**不**走 execGuarded（软闸会拒），
// 靠 SQL 自带的 role='user' 限定 + 库里的守卫触发器（按 OLD.role 放行）双约束。
// 想在这里改别的角色：先过 execGuarded，必被拒 —— 那是故意的。
func (s *ChatStore) UpdateMessageContent(sessionID string, id int64, content string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("chat: 编辑消息事务失败: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec("UPDATE messages SET content = ? WHERE id = ? AND session_id = ? AND role = 'user'", content, id, sessionID); err != nil {
		return fmt.Errorf("chat: 编辑消息失败: %w", err)
	}
	// FTS 同步更新（应用层管理索引——FTS5 delete 触发器不稳）
	if _, err := tx.Exec("DELETE FROM messages_fts WHERE rowid = ?", id); err != nil {
		return fmt.Errorf("chat: 编辑 FTS 删旧失败: %w", err)
	}
	if _, err := tx.Exec("INSERT INTO messages_fts(rowid, content) VALUES (?, ?)", id, content); err != nil {
		return fmt.Errorf("chat: 编辑 FTS 插新失败: %w", err)
	}
	return tx.Commit()
}

// SoftDeleteAfter — 批次C3(2026-09-10): 软删某消息之后的所有消息（active=0——可搜可恢复）
// 用于"编辑即截断重跑"/重生成——不硬删（FTS 仍可搜旧分支——对齐 Hermes 软归档哲学）
func (s *ChatStore) SoftDeleteAfter(sessionID string, afterID int64) (int, error) {
	res, err := s.db.Exec(
		"UPDATE messages SET active = 0 WHERE session_id = ? AND id > ? AND active = 1",
		sessionID, afterID)
	if err != nil {
		return 0, fmt.Errorf("chat: 软删截断失败: %w", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// LastUserMessage — 批次C3: 会话最后一条 user 消息（重生成用）
func (s *ChatStore) LastUserMessage(sessionID string) (*Message, error) {
	msgs, err := s.ListMessages(sessionID)
	if err != nil {
		return nil, err
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" {
			return msgs[i], nil
		}
	}
	return nil, nil
}

// MarkCompacted — 把指定消息标记为已压缩（active=false——不进上下文窗口）
func (s *ChatStore) MarkCompacted(sessionID string, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range ids {
		if _, err := tx.Exec("UPDATE messages SET active = 0, compacted = 1 WHERE id = ? AND session_id = ?", id, sessionID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ── 压缩·04：边界快照 + 区间守卫（写面）────────────────────────────────

// CompactBoundary — **开始压那一刻**的边界快照（from/to 区间 ＋ 本次要归档的 id 集）。
//
// 为什么必须有它：一次摘要要 2–4 分钟，这期间用户还会说话。那些消息的 id **大于** ToID
// （messages.id 是 AUTOINCREMENT 的全局单调行号 —— 库里的稳定单调键，只增不减、不受时钟影响）。
// 落库若按「当下 active 的消息」重算边界，新到的会被一起标成已压缩 ⇒ 用户刚说的话凭空消失。
// ⇒ 边界只在**开始压**时拍一次；摘要与软归档之后**只认这份快照**（正文一个字都不重算）。
type CompactBoundary struct {
	FromID    int64   // 快照内最小 id（含）
	ToID      int64   // 快照内最大 id（含）；归档 UPDATE **只碰** [FromID, ToID]
	Watermark int64   // 拍边界那一刻本会话最大 active id；比它大的 = 摘要期间新到（只用于读数与核对）
	IDs       []int64 // 快照内**本次要归档**的 id（区间内的空洞 = 约束承载消息，不许动）
}

// CompactWatermark — 拍边界那一刻本会话的最大消息 id（= 「摘要期间新到」的分界）。
//
// 取**整份 active 集**的 max，不是中段 ids 的 max：中段之后的保护尾早就躺在库里了，
// 它们 id 比 ToID 大，但**不是**「摘要期间新到的」—— 拿 ToID 当分界会把保护尾误算进 m。
func CompactWatermark(msgs []*Message) int64 {
	var m int64
	for _, x := range msgs {
		if x != nil && x.ID > m {
			m = x.ID
		}
	}
	return m
}

// CompactBoundaryOf — 由快照 id 列表派生边界（空 / 非法 / 重复 ⇒ 报错：宁可拒压，不无边界归档）。
//
// 取 min/max 而不是 ids[0]/ids[len-1]：调用方的 msgs 按 (timestamp, id) 排序，而插入摘要会让
// id 与时间序脱钩 ⇒ 首尾未必是极值；区间必须真的把集合**包住**才有守卫意义。
func CompactBoundaryOf(ids []int64) (CompactBoundary, error) {
	if len(ids) == 0 {
		return CompactBoundary{}, fmt.Errorf("chat: 压缩边界为空（拒绝无边界归档）")
	}
	b := CompactBoundary{FromID: ids[0], ToID: ids[0], IDs: append([]int64{}, ids...)}
	seen := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return CompactBoundary{}, fmt.Errorf("chat: 压缩边界含非法 id %d", id)
		}
		if _, dup := seen[id]; dup {
			return CompactBoundary{}, fmt.Errorf("chat: 压缩边界 id 重复 %d", id)
		}
		seen[id] = struct{}{}
		if id < b.FromID {
			b.FromID = id
		}
		if id > b.ToID {
			b.ToID = id
		}
	}
	return b, nil
}

// MarkCompactedRange — 带**区间守卫 + 行数守卫**的软归档（压缩·04 写面；MarkCompacted 的严格版）。
//
// 与 MarkCompacted 的分工（两处都必要，别合并）：
//   - MarkCompacted：逐 id UPDATE、无任何校验 —— 旧路径与既有单测在用，行为一字不动；
//   - 本函数：一次真压的落库口；SQL 里带区间守卫，落库后按 RowsAffected 对账，
//     不符 ⇒ 整笔 ROLLBACK 并点名原因（消息一条都不动）。
//
// 守卫四件（任一不成立 ⇒ 零写入 + error）：
//  1. 区间守卫 `id >= :from AND id <= :to`：比 ToID 大的（= 压缩期间新到的）在 SQL 层就碰不到；
//  2. 集合守卫 `id IN (快照 id…)`：**必须有**——id 与时间序是脱钩的（插入摘要会给它一个新 id、
//     却把它摆在旧位置上），所以「区间里的行」≠「快照里要归档的行」。实测教训：第二次压缩时
//     快照 11 条落在区间 11..31 里，区间上却还躺着 10 条保护尾 + 1 条旧摘要；纯区间 UPDATE
//     会期望 11 实得 21 ⇒ 若没有集合守卫，这不是「回滚」而是「把尾巴也翻了」。
//     区间内的空洞（must_survive 承载消息）也因此天然排除。
//  3. 行数守卫 `RowsAffected == len(IDs)`：快照里的行少翻一条（期间被删/被别的路归档）
//     ⇒ 回滚并报「期望/实得」——**不回退成「少标几条」**，那是静默损坏；
//  4. 区间外零触碰：UPDATE 前后各读一次「id > watermark 的 compacted 条数」，必须逐数相等
//     （这就是「期间新到 m 条不参与」的机器证明，不是嘴上说）。
//
// 返回 affected（真翻的行数）与 arrived（压缩期间新到的消息条数，供 📸 日志）。
func (s *ChatStore) MarkCompactedRange(sessionID string, b CompactBoundary) (affected, arrived int, err error) {
	if sessionID == "" {
		return 0, 0, fmt.Errorf("chat: 压缩边界缺 session_id")
	}
	if len(b.IDs) == 0 {
		return 0, 0, fmt.Errorf("chat: 压缩边界为空（拒绝无边界归档）")
	}
	for _, id := range b.IDs { // 边界必须真的包住集合 —— 不包就是边界错的，先报、不去猜
		if id < b.FromID || id > b.ToID {
			return 0, 0, fmt.Errorf("chat: 归档 id %d 不在边界 %d..%d 内（边界与集合不同源）", id, b.FromID, b.ToID)
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()

	// 「期间新到」的分界 = 拍边界那一刻的 watermark（没给水位就退回 ToID，只会多算不会少算）。
	// 它之后仍 active 的条数 = 摘要这 2–4 分钟里新写进来的消息数 m（进 📸 日志）；
	// 同时记下边界外 compacted 的条数 —— UPDATE 前后必须一字不差（区间外零触碰的机器证明）。
	newFrom := b.Watermark
	if newFrom < b.ToID {
		newFrom = b.ToID
	}
	var compactedOutsideBefore int
	if err = tx.QueryRow(
		`SELECT COUNT(*) FROM messages WHERE session_id = ? AND id > ? AND active = 1`,
		sessionID, newFrom).Scan(&arrived); err != nil {
		return 0, 0, fmt.Errorf("chat: 读压缩期间新到消息失败: %w", err)
	}
	if err = tx.QueryRow(
		`SELECT COUNT(*) FROM messages WHERE session_id = ? AND id > ? AND compacted = 1`,
		sessionID, newFrom).Scan(&compactedOutsideBefore); err != nil {
		return 0, 0, fmt.Errorf("chat: 读边界外压缩态失败: %w", err)
	}

	// 一条 UPDATE 拆 chunk 走（IN 变量数封顶 400，远低于 SQLite 变量上限），全部在同一事务里。
	for start := 0; start < len(b.IDs); start += compactRangeChunk {
		end := start + compactRangeChunk
		if end > len(b.IDs) {
			end = len(b.IDs)
		}
		chunk := b.IDs[start:end]
		q := `UPDATE messages SET active = 0, compacted = 1
		      WHERE session_id = ? AND id >= ? AND id <= ? AND active = 1
		        AND id IN (` + compactPlaceholders(len(chunk)) + `)`
		args := make([]any, 0, 3+len(chunk))
		args = append(args, sessionID, b.FromID, b.ToID)
		for _, id := range chunk {
			args = append(args, id)
		}
		res, xerr := tx.Exec(q, args...)
		if xerr != nil {
			return 0, arrived, fmt.Errorf("chat: 区间归档失败: %w", xerr)
		}
		n, _ := res.RowsAffected()
		affected += int(n)
	}
	if affected != len(b.IDs) {
		return affected, arrived, fmt.Errorf(
			"chat: 压缩边界行数不符（期望 %d 条 · 实得 %d 条 · 区间 %d..%d）—— 已回滚，消息一条未动",
			len(b.IDs), affected, b.FromID, b.ToID)
	}

	var compactedOutsideAfter int
	if err = tx.QueryRow(
		`SELECT COUNT(*) FROM messages WHERE session_id = ? AND id > ? AND compacted = 1`,
		sessionID, newFrom).Scan(&compactedOutsideAfter); err != nil {
		return affected, arrived, fmt.Errorf("chat: 复核边界外压缩态失败: %w", err)
	}
	if compactedOutsideAfter != compactedOutsideBefore {
		return affected, arrived, fmt.Errorf(
			"chat: 边界外被改动（id > %d 的 compacted 条数 %d → %d）—— 已回滚",
			newFrom, compactedOutsideBefore, compactedOutsideAfter)
	}

	if err = tx.Commit(); err != nil {
		return 0, arrived, err
	}
	return affected, arrived, nil
}

// compactRangeChunk — 单条 UPDATE 的 IN 变量上限（SQLite 默认 999 个变量，留足余量）。
const compactRangeChunk = 400

// compactPlaceholders — 生成 "?,?,?"（只给 IN/NOT IN 子句用；调用方按 holes 条数封顶，远低于 SQLite 变量上限）。
func compactPlaceholders(n int) string {
	if n <= 0 {
		return ""
	}
	buf := make([]byte, 0, n*2)
	for i := 0; i < n; i++ {
		if i > 0 {
			buf = append(buf, ',')
		}
		buf = append(buf, '?')
	}
	return string(buf)
}

// InsertSummaryMid — 压缩摘要插入（role=user【历史摘要】——llama-server system 须唯一在开头）
// 插在 beforeID（压缩段首条）之前——顺序: 首 N 条 → 摘要 → 尾 N 条
// MarkOldSummariesCompacted — #06：一次压缩只留**最新一份**摘要。
//
// 为什么需要它：摘要消息带「【历史摘要】」前缀，插在被压段首条之前。下一轮压缩时，
// 若这条旧摘要落在保护头部（CompactProtectFirstN）里，MarkCompacted 扫不到它 ⇒
// 它会一直 active，和新摘要同时占上下文，而且新摘要还会重复旧内容（滚雪球）。
//
// 语义（压缩·06 摘要替换制）：把本会话**除 keepID 之外**、仍 active 的摘要统一标成
// active=0 / compacted=1 / **superseded=1**（被新摘要取代）。**只标不删** —— 行与 content
// 一个字节都不动，session_search / 审计仍可取回原文。
func (s *ChatStore) MarkOldSummariesCompacted(sessionID string, keepID int64) (int, error) {
	// 注意：**不能**只筛 active=1 —— 落在本次压缩区间里的旧摘要会先被 MarkCompactedRange
	// 标成 active=0，那样就永远拿不到 superseded 标记（压缩·06 实测踩到）。这里是「除 keepID 外
	// 的**全部**摘要」，重复标已有标记的行是幂等的。
	// 先数「本次**新**标 superseded」的条数（幂等口径：重复跑应返回 0，老测试也按这个断言）。
	var newly int
	if err := s.db.QueryRow(
		`SELECT count(*) FROM messages WHERE session_id = ? AND id <> ?
		   AND content LIKE '【历史摘要】%' AND COALESCE(superseded, 0) = 0`,
		sessionID, keepID).Scan(&newly); err != nil {
		return 0, fmt.Errorf("chat: 统计待标旧摘要失败: %w", err)
	}
	if _, err := s.db.Exec(
		`UPDATE messages SET active = 0, compacted = 1, superseded = 1
		 WHERE session_id = ? AND id <> ?
		   AND content LIKE '【历史摘要】%'`, sessionID, keepID); err != nil {
		return 0, fmt.Errorf("chat: 旧摘要归档失败: %w", err)
	}
	return newly, nil
}

func (s *ChatStore) InsertSummaryMid(sessionID, summary string, beforeID int64) (int64, error) {
	return s.InsertSummaryMidFlagged(sessionID, summary, beforeID, "")
}

// InsertSummaryMidFlagged — 同 InsertSummaryMid，另带 suspect 标记（#08：summary_injection）。
// 标记只写 messages.suspect 一格；content 与 summary 逐字节相同（硬约束：摘要内容不许改）。
func (s *ChatStore) InsertSummaryMidFlagged(sessionID, summary string, beforeID int64, suspect string) (int64, error) {
	if summary == "" {
		return 0, nil
	}
	// 取 firstID 的 timestamp 作为基准
	var base float64
	err := s.db.QueryRow("SELECT timestamp FROM messages WHERE id = ?", beforeID).Scan(&base)
	if err != nil {
		base = float64(time.Now().Unix())
	}
	content := "【历史摘要】" + summary
	// P4-39 T7: 摘要角色交替——查 beforeID 前一条 role——摘要用相反（防连续同角色）
	prevRole := ""
	_ = s.db.QueryRow("SELECT role FROM messages WHERE id < ? AND session_id = ? ORDER BY id DESC LIMIT 1",
		beforeID, sessionID).Scan(&prevRole)
	sumRole := "assistant"
	if prevRole == "assistant" {
		sumRole = "user"
	}
	res, err := s.db.Exec(
		"INSERT INTO messages (session_id, role, content, active, compacted, timestamp, suspect, bytes) VALUES (?, ?, ?, 1, 0, ?, ?, ?)",
		sessionID, sumRole, content, base-0.001, suspect, len([]byte(content)))
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	// FTS 同步（摘要也搜索）
	if _, err := s.db.Exec("INSERT INTO messages_fts (rowid, content) VALUES (?, ?)", id, content); err != nil {
		return 0, err
	}
	return id, nil
}

// CompressHistory — 一站式压缩（ShouldCompact 为 true 时调用——生成摘要 + 标记 + 插入）
// 返回: (是否执行了压缩)  P4-39 model 参数——按模型 ctx 算阈值
func (s *ChatStore) CompressHistory(ctx context.Context, infer *ChatInfer, sessionID, model string, msgs []*Message) (bool, error) {
	// P4-39 T6: 会话级压缩锁——压缩中防并发双压（第二个请求直接跳过）
	if _, loaded := s.compactLocks.LoadOrStore(sessionID, struct{}{}); loaded {
		return false, nil
	}
	defer s.compactLocks.Delete(sessionID)
	if !ShouldCompactPtr(msgs, model) {
		return false, nil
	}
	var summarySrc []Message
	var compressIDs []int64
	for i := CompactProtectFirstN; i < len(msgs)-CompactProtectLastN; i++ {
		summarySrc = append(summarySrc, *msgs[i])
		compressIDs = append(compressIDs, msgs[i].ID)
	}
	if len(summarySrc) == 0 || len(compressIDs) == 0 {
		return false, nil
	}
	summary, err := CompactRequest(ctx, infer.GatewayURL, infer.AuthToken, sessionID, model, summarySrc)
	if err != nil {
		// 压缩失败不阻塞对话（跳过压缩——下次再试）
		return false, nil
	}
	// P4-39 Phase 1: 剪除中间段旧工具结果（>200 字符——落库占位——省上下文——Hermes 4 阶段）
	if err := s.PruneOldToolResults(sessionID, summarySrc); err != nil {
		return false, nil
	}
	if err := s.MarkCompacted(sessionID, compressIDs); err != nil {
		return false, nil
	}
	// 摘要插在压缩段首条之前
	if _, err := s.InsertSummaryMid(sessionID, summary, compressIDs[0]); err != nil {
		return false, nil
	}
	return true, nil
}

// PruneOldToolResults — P4-39 Phase 1: 剪除旧工具结果（>200 字符→占位——无 LLM 调用——省上下文）
// Hermes 4 阶段 Phase 1 对标——本地小模型上下文金贵——旧工具结果是最大头
const compactPrunePlaceholder = "[旧工具输出已清空以节省上下文]"

func (s *ChatStore) PruneOldToolResults(sessionID string, msgs []Message) error {
	for _, m := range msgs {
		if m.ToolName != "" && len([]rune(m.Content)) > 200 {
			// #03：只写「发送版」，不动 content —— 原文留在库里，session_search 仍可取回
			// ★ 压缩·03 铁规：走 execGuarded ⇒ 若哪天有人把这里改回 `SET content`，
			//   会在落库前当场报 `❌ 拒绝回写原文`（软闸），库里的守卫触发器是第二道。
			if _, err := s.execGuarded("UPDATE messages SET pruned_content = ? WHERE id = ? AND session_id = ?",
				compactPrunePlaceholder, m.ID, sessionID); err != nil {
				return fmt.Errorf("chat: 剪除工具结果失败: %w", err)
			}
		}
	}
	return nil
}

// DeleteSessionMessages — 删会话全部消息（硬删——90 天销毁）
func (s *ChatStore) DeleteSessionMessages(sessionID string) error {
	_, err := s.db.Exec("DELETE FROM messages WHERE session_id = ?", sessionID)
	if err != nil {
		return fmt.Errorf("chat: 删消息失败: %w", err)
	}
	return nil
}

// errNoRows — 供外部判断
var errNoRows = sql.ErrNoRows

// assistantOrdinal — 该消息在会话里是第几条 assistant（🧹 日志「第 N 轮」的口径）。
func (s *ChatStore) assistantOrdinal(sessionID string, id int64) int {
	var n int
	if err := s.db.QueryRow(
		`SELECT COUNT(*) FROM messages WHERE session_id = ? AND role = 'assistant' AND id <= ?`,
		sessionID, id).Scan(&n); err != nil {
		return 0
	}
	return n
}

// ListSuspectMessages — 只读取证面：被标成 bad_tool_round 的消息（原文照旧，只多一格标记）。
// sessionID 传空 ⇒ 全库。为什么单开一条查询而不动 List/GetActive 的 SELECT：标记列不参与任何
// 读路径，改既有查询会牵动全部 Scan 口；取证与统计只要这一条。
func (s *ChatStore) ListSuspectMessages(sessionID string) ([]*Message, error) {
	rows, err := s.db.Query(
		`SELECT id, session_id, role, content, COALESCE(tool_calls, ''), timestamp
		 FROM messages
		 WHERE (? = '' OR session_id = ?) AND COALESCE(suspect, '') = ?
		 ORDER BY timestamp, id`,
		sessionID, sessionID, SuspectBadToolRound)
	if err != nil {
		return nil, fmt.Errorf("chat: 查坏格式轮失败: %w", err)
	}
	defer rows.Close()
	var out []*Message
	for rows.Next() {
		m := &Message{Suspect: SuspectBadToolRound}
		if err := rows.Scan(&m.ID, &m.SessionID, &m.Role, &m.Content, &m.ToolCalls, &m.Timestamp); err != nil {
			return nil, fmt.Errorf("chat: 读坏格式轮失败: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
