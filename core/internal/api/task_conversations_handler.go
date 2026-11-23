package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// TaskConversationsHandler —— GET /api/tasks/{id}/conversations
//
// ★ 2026-11-23（task-1795069760561803000）：UI 对话树的数据面。
//
//	返回「父会话 + 各步会话」骨架（step_n / message_count / machine），
//	消息本体由 UI 点开时再走既有 `/api/chat/sessions/{sid}/messages` 懒加载。
//
// 口径：
//   - 只读，不写库；
//   - 找不到会话 ⇒ `parent=null · steps=[]`（200，不是 404：任务可能还没起过）；
//   - 父会话判定：step_n=0 的第一条（若全 >0，则步号最小者兼作父，避免空树）。
func (h *Handlers) TaskConversationsHandler(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeErrorCode(w, http.StatusBadRequest, "MISSING_TASK_ID", "缺任务 id")
		return
	}
	if h.ChatStore == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "CHAT_STORE_NOT_READY", "对话库未就绪")
		return
	}
	rows, err := h.ChatStore.ListTaskConversations(id)
	if err != nil {
		writeErrorCode(w, http.StatusInternalServerError, "CONVERSATIONS_READ_FAILED", "读任务对话树失败: "+err.Error())
		return
	}
	var parent any = nil
	steps := make([]any, 0, len(rows))
	for i, row := range rows {
		if i == 0 {
			parent = row // 排序已保证 step_n=0 在前；全 >0 时取最小步号那条当父
			continue
		}
		steps = append(steps, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"task_id": id,
		"parent":  parent,
		"steps":   steps,
		"count":   len(rows),
	})
}
