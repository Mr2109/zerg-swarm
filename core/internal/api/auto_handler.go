package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// 片7 auto-cli-auto：主控端点 POST /api/core/auto/run {"id":"<behavior id>"}
// 手动触发一次（绕过保护窗与 P0 上限，人验收用）；记账同一本 auto-behaviors.jsonl。
// 返回 {"ok":bool,"result":"ok|fail|timeout","id":..,"ms":..,"evidence":..,"err":..}
func CoreAutoRunHandler(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ID == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"ok":false,"error":"missing id"}`))
		return
	}
	b, err := FindBehavior(body.ID)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprintf(w, `{"ok":false,"error":%q}`, err.Error())
		return
	}
	row := runAutoBehaviorOnce(*b, fmt.Sprintf("%s@manual-%s", b.ID, time.Now().Format(time.RFC3339Nano)))
	w.Header().Set("Content-Type", "application/json")
	out, _ := json.Marshal(map[string]any{
		"ok": row.OK, "id": row.ID, "result": row.Result, "ms": row.Ms,
		"evidence": row.Evidence, "err": row.Err,
	})
	_, _ = w.Write(out)
}
