package api

import (
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/codeopt"
)

// codeoptStateDir 取状态目录（与主控同一口径：ZERG_STATE_DIR 优先，缺省 ~/.zerg/state）。
func codeoptStateDir() string {
	if v := os.Getenv("ZERG_STATE_DIR"); v != "" {
		return v
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".zerg", "state")
}

// CodeoptStatus 是 GET /api/codeopt/status 的响应体。
type CodeoptStatus struct {
	Schema     string         `json:"schema"`
	Kind       string         `json:"kind"`
	Enabled    bool           `json:"enabled"`
	Units      map[string]int `json:"units"`
	PoolSize   int            `json:"pool_size"`
	LastScanTS string         `json:"last_scan_ts"`
	StateDir   string         `json:"state_dir"`
}

// CodeoptStatusHandler 处理 GET /api/codeopt/status（只读 · 零写盘）。
//
// 语义约定（UI 靠它判「未启用」）：
//   - 状态目录不存在 ⇒ enabled=false、全 0、**仍返 200**（不当作错误）；
//   - 进度件坏行按 OpenProgress 同口径跳过，不报错；
//   - 本 handler 不建任何目录、不写任何件。
func (h *Handlers) CodeoptStatusHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeErrorCode(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "只支持 GET")
		return
	}

	dir := filepath.Join(codeoptStateDir(), "codeopt")
	resp := CodeoptStatus{
		Schema:   "zerg/v1",
		Kind:     "CodeoptStatus",
		Enabled:  false,
		Units:    map[string]int{"pending": 0, "scanning": 0, "patched": 0, "pooled": 0, "done": 0, "failed": 0, "skipped": 0},
		StateDir: dir,
	}

	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		resp.Enabled = true

		if p, err := codeopt.OpenProgress(dir); err == nil {
			for k, v := range p.CountByState() {
				resp.Units[string(k)] = v
			}
		}
		if cands, err := codeopt.ListCandidates(dir); err == nil {
			resp.PoolSize = len(cands)
		}
		if fi, err := os.Stat(filepath.Join(dir, "progress.jsonl")); err == nil {
			resp.LastScanTS = fi.ModTime().UTC().Format(time.RFC3339)
		}
	}

	writeJSON(w, http.StatusOK, resp)
}
