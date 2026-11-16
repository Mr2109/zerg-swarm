package api

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// taskPrefetch —— 任务开跑前的**系统预检索**（Mr2109 2026-11-16 定：「系统要帮模型快速找到它需要的内容」）。
//
// 背景：执行器只给模型 `zerg` / `doc_search` / `write_file` / `patch_file` 四个工具，
// 模型开局没有地图 ⇒ 一轮轮 `zerg code show` 整文件（实测单次回执 9.5K 字、单任务 100+ 轮）。
// 这里在**系统侧**先按任务描述里的关键词扫一遍 Go 源，把「文件:行 + 该行原文」清单塞进首轮提示，
// 让模型第一轮就能直接 `zerg code show <件:起-止>` 取片段，而不是先花十轮找位置。
//
// 成本上限（防拖慢）：最多 6000 个 .go 文件、单文件 256KB、命中 12 条、扫描 3 秒软上限。
func taskPrefetch(desc string) string {
	kws := prefetchKeywords(desc)
	if len(kws) == 0 {
		return ""
	}
	root := detectRepoRoot()
	if root == "" {
		return ""
	}
	type hit struct {
		file string
		line int
		text string
	}
	var hits []hit
	files := 0
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}
		if info.IsDir() {
			base := filepath.Base(path)
			if base == ".git" || base == "tmp" || base == "vendor" || base == "node_modules" || base == ".zerg" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || info.Size() > 256<<10 {
			return nil
		}
		files++
		if files > 6000 || len(hits) >= 12 {
			return filepath.SkipDir
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		for i, ln := range strings.Split(string(data), "\n") {
			for _, kw := range kws {
				if strings.Contains(ln, kw) {
					hits = append(hits, hit{file: rel, line: i + 1, text: strings.TrimSpace(truncateRunes(ln, 120))})
					break
				}
			}
			if len(hits) >= 12 {
				return filepath.SkipDir
			}
		}
		return nil
	})
	if len(hits) == 0 {
		return ""
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].file != hits[j].file {
			return hits[i].file < hits[j].file
		}
		return hits[i].line < hits[j].line
	})
	var b strings.Builder
	b.WriteString("\n\n## 相关位置（系统预检索 · 直接 `zerg code show <件>:<起>-<止>` 取上下文，别整文件读）\n")
	for _, h := range hits {
		b.WriteString("- " + h.file + ":" + strconv.Itoa(h.line) + "  " + h.text + "\n")
	}
	return b.String()
}

// prefetchKeywords —— 从任务描述里抽关键词（中文串取 2-4 字连续段，英文/标识符取长度≥4 的词）。
func prefetchKeywords(desc string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if len([]rune(s)) < 2 || seen[s] || len(out) >= 8 {
			return
		}
		seen[s] = true
		out = append(out, s)
	}
	// 反引号 / 引号里的标识符优先（任务描述常写 `cmdTaskDone`、`runChatTask` 这类精确名）
	for _, seg := range strings.FieldsFunc(desc, func(r rune) bool { return r == '`' || r == '"' || r == '「' || r == '」' }) {
		if isIdentLike(seg) {
			add(seg)
		}
	}
	for _, w := range strings.FieldsFunc(desc, func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-')
	}) {
		if isIdentLike(w) {
			add(w)
		}
	}
	return out
}

func isIdentLike(s string) bool {
	if len([]rune(s)) < 3 {
		return false
	}
	hasLetter := false
	for _, r := range s {
		if unicode.IsLetter(r) || r == '_' {
			hasLetter = true
		}
	}
	return hasLetter
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// detectRepoRoot —— 仓根（优先当前工作目录向上找 go.mod，其次固定 AHZ 路径）。
func detectRepoRoot() string {
	if wd, err := os.Getwd(); err == nil {
		for d := wd; d != "/" && d != "."; d = filepath.Dir(d) {
			if _, err := os.Stat(filepath.Join(d, "core", "go.mod")); err == nil {
				return d
			}
			if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
				return d
			}
		}
	}
	if _, err := os.Stat("<repo>/core/go.mod"); err == nil {
		return "<repo>"
	}
	return ""
}
