package chat

// ArchiveSessionsByTask —— 把某任务的旧步骤会话全部归档（archived=1），供 task reset 用。
// ★ 2026-12-15（实测：reset 后 UI 仍列着该任务之前的 8 个「第 1 步」会话 ⇒ 看着不像重置过）。
func (s *ChatStore) ArchiveSessionsByTask(taskID string) (int64, error) {
	if s == nil || taskID == "" {
		return 0, nil
	}
	res, err := s.db.Exec("UPDATE sessions SET archived = 1 WHERE parent_task_id = ?", taskID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}
