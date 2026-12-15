package chat

// TaskConversationRow —— 任务对话树里的一行（父会话 step_n=0，各步会话 step_n≥1）。
//
// ★ 2026-11-23（task-1795069760561803000 · UI 对话树）：一个任务的每次执行 = 一条父会话 +
//
//	每步一条子会话（每步新会话是 D2/§3.2 的硬要求：同 session 跨步必爆上下文）。
//	UI 要能「默认折叠到步级、点开看消息与工具调用」⇒ 这里只给树骨架（谁、第几步、多少条消息），
//	消息本体仍走既有 `/api/chat/sessions/{id}/messages` 懒加载。
type TaskConversationRow struct {
	SessionID    string  `json:"session_id"`
	StepN        int     `json:"step_n"`
	Title        string  `json:"title"`
	Source       string  `json:"source"`
	Machine      string  `json:"machine,omitempty"`
	MessageCount int     `json:"message_count"`
	CreatedAt    float64 `json:"created_at"`
}

// ListTaskConversations —— 按任务 id 列出它的父会话与各步会话（step_n 升序，同 step 按时间）。
//
// 幂等/只读：纯查询，不写库。找不到 ⇒ 空切片 + nil（不是错误：任务可能还没起过会话）。
func (s *ChatStore) ListTaskConversations(taskID string) ([]TaskConversationRow, error) {
	rows, err := s.db.Query(`
		SELECT id, COALESCE(step_n, 0), COALESCE(title, ''), COALESCE(source, 'desktop'),
		       COALESCE(machine, ''), COALESCE(message_count, 0), created_at
		FROM sessions
		WHERE parent_task_id = ? AND COALESCE(archived, 0) = 0
		ORDER BY step_n ASC, created_at ASC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TaskConversationRow, 0, 8)
	for rows.Next() {
		var r TaskConversationRow
		if err := rows.Scan(&r.SessionID, &r.StepN, &r.Title, &r.Source, &r.Machine, &r.MessageCount, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
