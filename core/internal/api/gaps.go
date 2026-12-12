// gaps.go —— 缺口账的**结构化**只读出口（P3 · 2026-12-12）。
//
// 为什么新开一个口：`/api/gap-pools/gaps` 只管**分页发原文行**（body 是 JSONL 原串），
// 界面要按 prio 排序、按 state 过滤、拿 id 去连任务，都得在前端再解一遍 JSON —— 两把尺必漂。
//
// 口径：
//   - 真源 = `<状态目录>/zerg-cli-gaps.jsonl`（与 `zerg gap ls` 同一份，✗ 不另存一份）
//   - 默认只出 `仍缺`；`?state=` 可点名（已解/不做/全部）
//   - 排序：prio（P0<P1<P2<其他）→ id 倒序（新在前）
//   - 坏行 ⇒ 跳过并计数进 `bad_lines`（✗ 静默当空、✗ 整包 500）
package api

import (
	"encoding/json"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// GapItem —— 缺口一行（只出界面要用的格，原始字面量留在真源里）。
type GapItem struct {
	ID         string `json:"id"`
	State      string `json:"state"`
	Prio       string `json:"prio,omitempty"`
	Impact     string `json:"impact,omitempty"`
	WantFamily string `json:"want_family,omitempty"`
	WantAction string `json:"want_action,omitempty"`
	Symptom    string `json:"symptom,omitempty"`
	FoundAt    string `json:"found_at,omitempty"`
	SolvedKind string `json:"solved_kind,omitempty"`
}

// GapsHandler —— GET /api/gaps?state=仍缺&limit=200
func (h *Handlers) GapsHandler(w http.ResponseWriter, r *http.Request) {
	path := statepath.File("zerg-cli-gaps.jsonl")
	buf, err := os.ReadFile(path)
	if err != nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "GAP_LEDGER_UNREADABLE",
			"读不到缺口账："+path+"（"+err.Error()+"）")
		return
	}
	wantState := strings.TrimSpace(r.URL.Query().Get("state"))
	if wantState == "" {
		wantState = "仍缺"
	}
	limit := 200
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, e := strconv.Atoi(v); e == nil && n > 0 && n <= 5000 {
			limit = n
		}
	}

	var items []GapItem
	bad := 0
	for _, line := range strings.Split(string(buf), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var g GapItem
		if err := json.Unmarshal([]byte(line), &g); err != nil || g.ID == "" {
			bad++
			continue
		}
		// "全部" / "all" ⇒ 不过滤（界面要统计总数时用）
		if wantState != "全部" && wantState != "all" && g.State != wantState {
			continue
		}
		items = append(items, g)
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Prio != items[j].Prio {
			return prioRank(items[i].Prio) < prioRank(items[j].Prio)
		}
		return items[i].ID > items[j].ID
	})
	total := len(items)
	truncated := false
	if len(items) > limit {
		items = items[:limit]
		truncated = true
	}
	if items == nil {
		items = []GapItem{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"schema": "zerg/v1", "kind": "GapList", "items": items,
		"count": len(items), "total": total, "truncated": truncated,
		"bad_lines": bad, "state": wantState, "source": path,
	})
}

// prioRank —— P0 < P1 < P2 < 其他（没有 prio 的排后面，✗ 当 P0）。
func prioRank(p string) int {
	switch strings.ToUpper(strings.TrimSpace(p)) {
	case "P0":
		return 0
	case "P1":
		return 1
	case "P2":
		return 2
	case "P3":
		return 3
	}
	return 9
}
