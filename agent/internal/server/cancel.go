// cancel.go —— 显式取消端点（设计稿 §38.1 · G1）。
//
//	POST /infer/cancel?job=<id>   ⇒ {cancelled:true|false}
//
// 只取消**本端登记的**任务；未知 id 回 cancelled=false 而非报错（幂等：重复取消/竞态都安全）。
package server

import (
	"encoding/json"
	"net/http"
)

func (s *Server) handleInferCancel(w http.ResponseWriter, r *http.Request) {
	if !s.checkAuth(w, r) {
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	id := r.URL.Query().Get("job")
	ok := false
	if id != "" && s.jobs != nil {
		ok = s.jobs.cancel(id)
	}
	writeJSONResp(w, http.StatusOK, map[string]any{"job": id, "cancelled": ok})
}

func writeJSONResp(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
