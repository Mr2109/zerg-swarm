package api

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// gap_pool_api.go — 只读缺口面 API（给 UI 取数据）
//
//   - GET /api/gap-pools              —— 两个缺口池的概要清单（各一个 total/missing）
//   - GET /api/gap-pools/gap-candidates —— 「执行者意见队列」（gap candidate 池）
//   - GET /api/gap-pools/gaps          —— 「缺口队列」（正式缺口账）
//
// 两个端点都只读池件（~/.zerg/state/*.jsonl）：返回该池总条数 + 最近 20 行
// （逐行原文，不解析结构）。池件不存在时返回 total=0、missing=true，
// 但 path 仍如实给出，便于前端定位。
//
// 池件名写死（与 cmd/zerg 落地口径一致）：
//   - 执行者意见队列：zerg-cli-gap-candidates.jsonl
//   - 缺口队列        : zerg-cli-gaps.jsonl

// gapPool 单个缺口池件的路由 handler 与元信息。
type gapPool struct {
	name string // 回执字段 pool 名
	file string // 池件名（在 statepath.Dir() 下）
}

// gapPools —— 本文件登记的两个池，顺序即路由顺序（前端可据此枚举）。
var gapPools = []gapPool{
	{name: "gap-candidates", file: "zerg-cli-gap-candidates.jsonl"},
	{name: "gaps", file: "zerg-cli-gaps.jsonl"},
}

// gapPoolResponse 单一池的端点回执。
//
//	total    — 该池全部条数（行数）
//	missing  — 池件不存在（total 必为 0）
//	path     — 池件绝对路径（不存在也给，便于定位
//	offset   — 本次返回的起始偏移（缺省 0）
//	limit    — 本次返回的条数上限（缺省 200，硬顶 1000）
//	lines    — 分页窗口 [offset, offset+limit) 内逐条固定字段记录（缺省只回 20）
type gapPoolResponse struct {
	Pool    string          `json:"pool"`
	Total   int             `json:"total"`
	Missing bool            `json:"missing"`
	Path    string          `json:"path"`
	Offset  int             `json:"offset"`
	Limit   int             `json:"limit"`
	Lines   []gapPoolRecord `json:"lines"`
}

// gapPoolRecord 单条固定字段（前端不再靠 or_else 猜 want/symptom/created_at/found_at）。
// body 取 raw/symptom/issue/text 任一，when 取 created_at/found_at/when 任一。
type gapPoolRecord struct {
	CID    string `json:"cid"`
	Status string `json:"status"`
	// SolvedAt —— 已解时刻（缺口账有；UI 按「已解超过一个月」分到归档组）
	SolvedAt string `json:"solved_at,omitempty"`
	Body     string `json:"body"`
	When     string `json:"when"`
}

// jsonFieldStr 取 JSON 值里的一枚字段为字符串：字符串值原样返回，非字符串值退回原字节 trimmed。
func jsonFieldStr(v json.RawMessage) string {
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		return s
	}
	return strings.TrimSpace(string(v))
}

// parseGapRecord 把池件一行 JSON 解析成统一四键（cid/status/body/when）。
// 字段名随池子漂移：body 优先 raw/symptom/issue/text，when 优先 created_at/found_at/when。
func parseGapRecord(raw []byte) gapPoolRecord {
	var obj map[string]json.RawMessage
	_ = json.Unmarshal(raw, &obj)
	var g gapPoolRecord
	if v, ok := obj["cid"]; ok {
		g.CID = jsonFieldStr(v)
	}
	// ★ 2026-11-24（Mr2109：「缺口账看不出每条的状态」）：
	//   两个池的字段名不同 —— 意见池是 `status`（pending/dispatched/…），
	//   缺口账是 `state`（仍缺/已解/不做）。旧码只读 `status` ⇒ 缺口账每一行状态恒空。
	//   先 status，缺了退 state（两边都认，前端只拿一个 `status` 字段）。
	if v, ok := obj["status"]; ok {
		g.Status = jsonFieldStr(v)
	}
	if strings.TrimSpace(g.Status) == "" {
		if v, ok := obj["state"]; ok {
			g.Status = jsonFieldStr(v)
		}
	}
	for _, k := range []string{"raw", "symptom", "issue", "text"} {
		if v, ok := obj[k]; ok {
			g.Body = jsonFieldStr(v)
			break
		}
	}
	// ★ 2026-11-24：缺口账的"已解时间"用于归档分组（超过一个月 ⇒ 归档）
	if v, ok := obj["solved_at"]; ok {
		g.SolvedAt = jsonFieldStr(v)
	}
	for _, k := range []string{"created_at", "found_at", "when"} {
		if v, ok := obj[k]; ok {
			g.When = jsonFieldStr(v)
			break
		}
	}
	return g
}

// readPoolTail 读池件：全部行数 + 分页窗口 [offset, offset+limit) 内的固定字段记录 + 文件是否存在标记。
// offset 越界（≥ total）⇒ 返回空记录（total 仍如实），不报 missing/500。
// 空行不计入 total。
func readPoolTail(absPath string, offset, limit int) (total int, recs []gapPoolRecord, missing bool) {
	f, err := os.Open(absPath)
	if err != nil {
		return 0, []gapPoolRecord{}, true
	}
	defer f.Close()

	var all []gapPoolRecord
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}
		all = append(all, parseGapRecord([]byte(line)))
	}
	if err := scanner.Err(); err != nil {
		// 读到一半出错：仍把已读的算进去（partial read），不算 missing。
		missing = false
	}
	total = len(all)
	if offset >= total {
		return total, []gapPoolRecord{}, false
	}
	end := offset + limit
	if end > total {
		end = total
	}
	recs = all[offset:end]
	if recs == nil {
		recs = []gapPoolRecord{}
	}
	return total, recs, false
}

// GapPoolHandler 导出包装：main.go 的路由注册要用导出名。
// （原实现写在未导出方法里，单测直接测它 ⇒ 用例全绿而 build 红 —— 这类「绿但接不上」的坑
// 正是要靠整树 go build 才能抓到。）
func (h *Handlers) GapPoolHandler(w http.ResponseWriter, r *http.Request) {
	h.gapPoolHandler(w, r)
}

// gapPoolNameFromPath —— 从请求路径取池名。
//
// ★ 2026-11-24 实测：UI 的分页请求写成 `/api/gap-pools/gaps/?offset=…`（多一个尾斜杠），
// 旧码只剥前缀 ⇒ 池名成了 `gaps/`，与 `gaps` 不等 ⇒ 404 POOL_UNKNOWN ⇒ **界面显示为空**。
// ⇒ 前后尾斜杠一律去掉（任何客户端写法都能命中）；纯 `/api/gap-pools` 返回空串（走概要分支）。
func gapPoolNameFromPath(p string) string {
	if p == "/api/gap-pools" || p == "/api/gap-pools/" {
		return ""
	}
	if strings.HasPrefix(p, "/api/gap-pools/") {
		p = p[len("/api/gap-pools/"):]
	}
	return strings.Trim(p, "/")
}

// gapPoolHandler 统一缺口池端点：GET /api/gap-pools/<poolName>
// 由 main.go 启动时按 gapPools 注册；前端无需记池件名，用 name 取即可。
func (h *Handlers) gapPoolHandler(w http.ResponseWriter, r *http.Request) {
	name := gapPoolNameFromPath(r.URL.Path)
	if name == "" {
		// 兜底：直接 GET /api/gap-pools 列出全部池的概要（各一个 total+missing）。
		type poolSummary struct {
			Pool    string `json:"pool"`
			Total   int    `json:"total"`
			Missing bool   `json:"missing"`
		}
		var summaries []poolSummary
		for _, p := range gapPools {
			abs := statepath.File(p.file)
			total, _, missing := readPoolTail(abs, 0, 0)
			summaries = append(summaries, poolSummary{Pool: p.name, Total: total, Missing: missing})
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"pools": summaries,
		})
		return
	}

	var target *gapPool
	for i := range gapPools {
		if gapPools[i].name == name {
			target = &gapPools[i]
			break
		}
	}
	if target == nil {
		writeErrorCode(w, http.StatusNotFound, "POOL_UNKNOWN", "未知缺口池: "+name)
		return
	}

	abs := statepath.File(target.file)
	// ★ 2026-11-24（任务「UI 意见池显示不全」）：原写死 n=20 ⇒ UI 只看到几十条。
	//   改分页：offset/limit（limit 缺省 200、上限 1000），回执带 offset/limit/total 三格；
	//   每条为固定四字段（cid/status/body/when），前端不再靠 or_else 猜字段。
	limit := 200
	if v := r.URL.Query().Get("limit"); v != "" {
		if parsed, err := strconv.Atoi(v); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	if limit > 1000 {
		limit = 1000
	}
	offset := 0
	if v := r.URL.Query().Get("offset"); v != "" {
		if parsed, err := strconv.Atoi(v); err == nil && parsed > 0 {
			offset = parsed
		}
	}
	total, recs, missing := readPoolTail(abs, offset, limit)
	resp := gapPoolResponse{
		Pool:    target.name,
		Total:   total,
		Missing: missing,
		Path:    abs,
		Offset:  offset,
		Limit:   limit,
		Lines:   recs,
	}
	writeJSON(w, http.StatusOK, resp)
}
