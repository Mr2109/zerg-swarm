package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/chatdefault"
)

// ── 对话默认模型的 HTTP 面（UI 与 CLI 同源）──────────────────────────────────
//
// ★ 2026-11-23（Mr2109 定「本版做 UI 入口」）：CLI 已有 `zerg chat default`，桌面端也要能看/改。
//   两者必须写**同一份** `<状态目录>/chat-default-model.json`（唯一真源），不许各自存一份。
//
//	GET  /api/chat/default-model            ⇒ {model, source, from_file}
//	POST /api/chat/default-model {"model":…} ⇒ 写入并回新值（下一条对话请求即生效）
//	POST /api/chat/default-model {"clear":true} ⇒ 清除文件（回落 env/live/内置）

type chatDefaultModelReq struct {
	Model string `json:"model"`
	Clear bool   `json:"clear"`
	Note  string `json:"note,omitempty"`
}

// GetChatDefaultModel —— 当前对话默认模型 + 来源（人能判断「它到底是文件给的还是兜底」）。
func (h *ChatHandlers) GetChatDefaultModel(w http.ResponseWriter, r *http.Request) {
	model, source := defaultChatModelResolved()
	stored, fromFile := chatdefault.Read()
	writeJSON(w, http.StatusOK, map[string]any{
		"model":      model,
		"source":     source,
		"from_file":  fromFile,
		"file_path":  chatdefault.Path(),
		"file_model": stored.Model,
		"file_by":    stored.UpdatedBy,
	})
}

// SetChatDefaultModel —— 设置/清除对话默认模型（运行时可改，不重启）。
func (h *ChatHandlers) SetChatDefaultModel(w http.ResponseWriter, r *http.Request) {
	var req chatDefaultModelReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求体不是合法 JSON"})
		return
	}
	if req.Clear {
		if err := chatdefault.Clear(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		resetDefaultChatModelCache()
		model, source := defaultChatModelResolved()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "cleared": true, "model": model, "source": source})
		return
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "model 不能为空（要清除请给 {\"clear\":true}）"})
		return
	}
	if err := chatdefault.Write(model, "ui", strings.TrimSpace(req.Note)); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	resetDefaultChatModelCache()
	got, source := defaultChatModelResolved()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "model": got, "source": source})
}
