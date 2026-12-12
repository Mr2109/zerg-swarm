// tree.go —— 工作台的文件树数据面（P0 · B3 · 2026-12-12 · GAP-20261212-06）。
//
// 病：现有 `/api/docs?root=repo` 走 `filepath.Walk` 整树（fileroots.go:275，连 `.git` 都进）——
// 本仓实测 **108,806 件**，一次请求就是十万条路径，UI 必然卡死。
//
// 方案（C 路取证 + 我实测）：
//   - `mode=tracked`（默认）：`git ls-files -z` 一次给全树 —— 本仓 **3,788 件 / 145KB / 0.01s**；
//     再用 `git status --porcelain -uall -z` 补「未跟踪/已改」标记（未跟踪件 DIFF 里看不到，
//     在树上必须单独着色）
//   - `mode=lazy`：单层 `os.ReadDir`（展开节点用），忽略表集中一处
//
// 只读；不做服务端索引（引入失效/重建/并发写一套，收益不如这两条）。
package api

import (
	"bytes"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// treeIgnore —— 树里**永不展开**的目录（集中一处，✗ 散进各个判据）。
var treeIgnore = map[string]bool{
	".git": true, "target": true, "dist": true, "node_modules": true,
	"vendor": true, ".venv": true, "__pycache__": true, ".hermes": true,
}

// TreeEntry —— 树上一项。
type TreeEntry struct {
	Name     string `json:"name"`
	Path     string `json:"path"`             // 仓内相对路径
	Kind     string `json:"kind"`             // blob / tree
	Tracked  bool   `json:"tracked"`          // git 是否跟踪（false ⇒ 新件，树上单独着色）
	Status   string `json:"status,omitempty"` // M/A/D/?? （git status 两字符码的缩写）
	Size     int64  `json:"size,omitempty"`   // 仅 lazy 模式给
	Modified int64  `json:"mtime,omitempty"`  // 仅 lazy 模式给（unix 秒）
}

// TreeHandler —— GET /api/tree?root=repo&mode=tracked|lazy&path=<dir>&limit=<n>
func (h *Handlers) TreeHandler(w http.ResponseWriter, r *http.Request) {
	base := worktreeRepoRoot()
	if base == "" {
		writeErrorCode(w, http.StatusServiceUnavailable, "NO_REPO_ROOT", "取不到仓根（ZERG_REPO 未设 且 从可执行件上溯也没找到 .git）")
		return
	}
	mode := r.URL.Query().Get("mode")
	if mode == "" {
		mode = "tracked"
	}
	limit := 20000
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 200000 {
			limit = n
		}
	}
	switch mode {
	case "tracked":
		entries, total, err := treeTracked(base)
		if err != nil {
			writeErrorCode(w, http.StatusInternalServerError, "GIT_FAILED", err.Error())
			return
		}
		truncated := false
		if len(entries) > limit {
			entries = entries[:limit]
			truncated = true
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"schema": "zerg/v1", "kind": "Tree", "root": "repo", "mode": mode,
			"entries": entries, "total": total, "truncated": truncated,
		})
	case "lazy":
		rel := filepath.Clean("/" + r.URL.Query().Get("path")) // 前置 / ⇒ Clean 不会逃出根
		rel = strings.TrimPrefix(rel, "/")
		entries, truncated, err := treeLazy(base, rel, limit)
		if err != nil {
			writeErrorCode(w, http.StatusBadRequest, "READDIR_FAILED", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"schema": "zerg/v1", "kind": "Tree", "root": "repo", "mode": mode, "path": rel,
			"entries": entries, "truncated": truncated,
		})
	default:
		writeErrorCode(w, http.StatusBadRequest, "BAD_MODE", "mode 只认 tracked / lazy")
	}
}

// treeTracked —— `git ls-files -z` 全树 + `git status --porcelain=v1 -uall -z` 标记。
func treeTracked(base string) ([]TreeEntry, int, error) {
	out, err := gitZ(base, "ls-files", "-z")
	if err != nil {
		return nil, 0, err
	}
	status := map[string]string{}
	if so, serr := gitZ(base, "status", "--porcelain=v1", "-uall", "-z"); serr == nil {
		// 形如 " M path\0" / "?? path\0"（-z 下路径不转义）
		for _, rec := range strings.Split(string(so), "\x00") {
			if len(rec) < 4 {
				continue
			}
			code := strings.TrimSpace(rec[:2])
			p := rec[3:]
			if code == "" {
				continue
			}
			if strings.Contains(code, "?") {
				code = "??"
			}
			status[p] = code
		}
	}
	var entries []TreeEntry
	for _, p := range strings.Split(string(out), "\x00") {
		if p == "" {
			continue
		}
		entries = append(entries, TreeEntry{
			Name: filepath.Base(p), Path: p, Kind: "blob", Tracked: true, Status: status[p],
		})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	// 未跟踪件（`??`）：ls-files 不含它们 ⇒ 单独补进树，标 tracked=false
	seen := map[string]bool{}
	for _, e := range entries {
		seen[e.Path] = true
	}
	for p, code := range status {
		if code == "??" && !seen[p] {
			entries = append(entries, TreeEntry{Name: filepath.Base(p), Path: p, Kind: "blob", Tracked: false, Status: "??"})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	return entries, len(entries), nil
}

// treeLazy —— 单层读目录（忽略表集中一处）。
func treeLazy(base, rel string, limit int) ([]TreeEntry, bool, error) {
	dir := filepath.Join(base, rel)
	des, err := os.ReadDir(dir)
	if err != nil {
		return nil, false, err
	}
	// lazy 也要给 tracked —— 一条 `git ls-files -- <dir>` 足够（实测毫秒级），✗ 恒 false 骗界面
	trackedSet := map[string]bool{}
	if out, terr := gitZ(base, append([]string{"ls-files", "-z", "--"}, dirOrDot(rel))...); terr == nil {
		for _, p := range strings.Split(string(out), "\x00") {
			if p != "" {
				trackedSet[p] = true
			}
		}
	}
	var entries []TreeEntry
	truncated := false
	for _, de := range des {
		name := de.Name()
		if de.IsDir() && treeIgnore[name] {
			continue
		}
		p := name
		if rel != "" {
			p = filepath.Join(rel, name)
		}
		e := TreeEntry{Name: name, Path: p, Kind: "blob", Tracked: trackedSet[p]}
		if de.IsDir() {
			e.Kind = "tree"
		} else if info, ierr := de.Info(); ierr == nil {
			e.Size = info.Size()
			e.Modified = info.ModTime().Unix()
		}
		entries = append(entries, e)
		if len(entries) >= limit {
			truncated = true
			break
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Kind != entries[j].Kind {
			return entries[i].Kind == "tree" // 目录在前
		}
		return entries[i].Name < entries[j].Name
	})
	return entries, truncated, nil
}

// gitZ —— 跑一条只读 git 命令，-z 原样返回。
func gitZ(base string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = base
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	return out.Bytes(), err
}

// dirOrDot —— `git ls-files --` 要一个 pathspec；空路径 ⇒ "."。
func dirOrDot(rel string) string {
	if strings.TrimSpace(rel) == "" {
		return "."
	}
	return rel
}
