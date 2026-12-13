package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// MergeStatus 是 GET /api/tasks/merge-status 的响应体（只读 · 零写盘）。
//
// 为什么要有这个接口：三档（已合并/待合并/不需合并）现在落在 sidecar
// `<状态目录>/merge-state.json`，由 `~/.hermes/scripts/merge-state.sh --write` 生成。
// UI 要按档上色，就必须有个只读面能读到它 —— 但**不许**为了显示去改任务账
// （那会造出第二个真源，L5）。
//
// 语义约定（照 codeopt/status 的口径）：
//   - 件不存在 / 读不成 ⇒ Enabled=false、全 0、仍返 200（"未启用"不是错误）；
//   - 本 handler 不建目录、不写件、不触发重算（重算由收件 cron 负责）。
type MergeStatus struct {
	Schema  string           `json:"schema"`
	Kind    string           `json:"kind"`
	Enabled bool             `json:"enabled"`
	At      string           `json:"at"`
	Counts  map[string]int   `json:"counts"`
	Flags   map[string]int   `json:"flags"`
	Items   []map[string]any `json:"items"`
}

// MergeStatusHandler 处理 GET /api/tasks/merge-status。
func (h *Handlers) MergeStatusHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeErrorCode(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "只支持 GET")
		return
	}

	p := filepath.Join(codeoptStateDir(), "merge-state.json")
	resp := MergeStatus{
		Schema:  "zerg/v1",
		Kind:    "MergeStatus",
		Enabled: false,
		Counts:  map[string]int{"pending": 0, "merged": 0, "not_required": 0},
		Flags:   map[string]int{"conflict": 0, "superseded": 0, "none": 0},
		Items:   []map[string]any{},
	}

	raw, err := os.ReadFile(p)
	if err != nil {
		writeJSON(w, http.StatusOK, resp) // 未启用：仍然 200
		return
	}
	var doc struct {
		At     string           `json:"at"`
		Counts map[string]int   `json:"counts"`
		Flags  map[string]int   `json:"flags"`
		Items  []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		// 坏件 ⇒ 当"未启用"处理并如实标注，不假装有数据
		resp.At = "unreadable: " + time.Now().UTC().Format(time.RFC3339)
		writeJSON(w, http.StatusOK, resp)
		return
	}
	resp.Enabled = true
	resp.At = doc.At
	for k, v := range doc.Counts {
		resp.Counts[k] = v
	}
	for k, v := range doc.Flags {
		resp.Flags[k] = v
	}
	if doc.Items != nil {
		resp.Items = doc.Items
	}
	writeJSON(w, http.StatusOK, resp)
}
