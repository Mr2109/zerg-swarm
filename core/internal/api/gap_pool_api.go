package api

import (
	"bufio"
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
//	lines    — 最近 20 行逐行原文（未 truncate；缺省只回 20，?limit=0 则全量）
type gapPoolResponse struct {
	Pool    string   `json:"pool"`
	Total   int      `json:"total"`
	Missing bool     `json:"missing"`
	Path    string   `json:"path"`
	Lines   []string `json:"lines"`
}

// readPoolTail 读池件尾部 N 行（N<=0 = 全量）。
// 返回：全部行数、最近 min(N,total) 行、文件是否存在的标记。
func readPoolTail(absPath string, n int) (total int, tail []string, missing bool) {
	f, err := os.Open(absPath)
	if err != nil {
		return 0, []string{}, true
	}
	defer f.Close()

	var all []string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		all = append(all, line)
	}
	if err := scanner.Err(); err != nil {
		// 读到一半出错：仍把已读的算进去（partial read），不算 missing。
		missing = false
	}
	total = len(all)
	tail = []string{}
	if n <= 0 || n >= total {
		tail = append(tail, all...)
		return total, tail, false
	}
	tail = append(tail, all[total-n:]...)
	return total, tail, false
}

// GapPoolHandler 导出包装：main.go 的路由注册要用导出名。
// （原实现写在未导出方法里，单测直接测它 ⇒ 用例全绿而 build 红 —— 这类「绿但接不上」的坑
// 正是要靠整树 go build 才能抓到。）
func (h *Handlers) GapPoolHandler(w http.ResponseWriter, r *http.Request) {
	h.gapPoolHandler(w, r)
}

// gapPoolHandler 统一缺口池端点：GET /api/gap-pools/<poolName>
// 由 main.go 启动时按 gapPools 注册；前端无需记池件名，用 name 取即可。
func (h *Handlers) gapPoolHandler(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Path
	if strings.HasPrefix(name, "/api/gap-pools/") {
		name = name[len("/api/gap-pools/"):]
	} else if name == "/api/gap-pools" {
		name = ""
	}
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
			total, _, missing := readPoolTail(abs, 0)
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
	n := 20
	if v := r.URL.Query().Get("limit"); v != "" {
		if parsed, err := strconv.Atoi(v); err == nil {
			n = parsed
		}
	}
	total, lines, missing := readPoolTail(abs, n)
	resp := gapPoolResponse{
		Pool:    target.name,
		Total:   total,
		Missing: missing,
		Path:    abs,
		Lines:   lines,
	}
	writeJSON(w, http.StatusOK, resp)
}
