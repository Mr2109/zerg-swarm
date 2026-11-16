package api

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// taskPrefetch —— 任务开跑前的**系统预检索**（Mr2109 2026-11-16 定：「系统要帮模型快速找到它需要的内容」）。
//
// 背景：执行器只给模型 `zerg` / `doc_search` / `write_file` / `patch_file` 四个工具，
// 模型开局没有地图 ⇒ 一轮轮 `zerg code show` 整文件（实测单次回执 9.5K 字、单任务 100+ 轮）。
// 方案 A（Mr2109 2026-11-16 拍）：**不猜自然语言**，只用任务自带的结构化字段——
// slice_id、steps[].Text 里反引号包住的串、acceptance[] 里的 ASCII 标识符。
// 抽不出标识符 ⇒ **不注入**（宁缺勿滥，不拿猜测的噪声占上下文）。
//
// 上限（防拖慢）：命中 ≤12 条 / 扫 ≤6000 件 / 单件 ≤256KB。
func taskPrefetch(sliceID string, steps []TaskStep, acceptance []string) string {
	return taskPrefetchUntil(sliceID, steps, acceptance, time.Now().Add(2*time.Second))
}

func taskPrefetchUntil(sliceID string, steps []TaskStep, acceptance []string, deadline time.Time) string {
	kws := structuredKeywords(sliceID, steps, acceptance)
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
		if time.Now().After(deadline) {
			return filepath.SkipAll // 预算到：不再扫（慢盘上这一步能省几分钟）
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
	b.WriteString("\n\n## 相关位置（系统预检索 · 取自任务自带字段 · 直接 `zerg code show <件>:<起>-<止>` 取片段）\n")
	for _, h := range hits {
		b.WriteString("- " + h.file + ":" + strconv.Itoa(h.line) + "  " + h.text + "\n")
	}
	return b.String()
}

// prefetchWithBudget —— 带硬预算的预检索：慢盘/大仓扫不完就**放弃**（返回空），绝不阻塞任务。
// 2026-11-16 实测教训：无预算的 filepath.Walk 在 AHZ 卷上能把持锁段卡死 2.5 小时。
func prefetchWithBudget(sliceID string, steps []TaskStep, acceptance []string, budget time.Duration) string {
	ch := make(chan string, 1)
	go func() { ch <- taskPrefetch(sliceID, steps, acceptance) }()
	select {
	case out := <-ch:
		return out
	case <-time.After(budget):
		return ""
	}
}

// structuredKeywords —— 只从结构化字段抽**标识符**（不猜自然语言）。
func structuredKeywords(sliceID string, steps []TaskStep, acceptance []string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if !isIdentifierToken(s) || seen[s] || len(out) >= 8 {
			return
		}
		seen[s] = true
		out = append(out, s)
	}
	add(sliceID)
	for _, st := range steps {
		for _, seg := range quotedSegments(st.Text) {
			add(seg)
		}
	}
	for _, a := range acceptance {
		for _, tok := range identTokens(a) {
			add(tok)
		}
	}
	return out
}

// quotedSegments —— 反引号/双引号包住的片段。
func quotedSegments(s string) []string {
	var out []string
	for _, q := range []string{"`", "\""} {
		parts := strings.Split(s, q)
		for i := 1; i < len(parts); i += 2 {
			out = append(out, parts[i])
		}
	}
	return out
}

// identTokens —— 从一段文本里挑「像标识符」的词。
func identTokens(s string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(s, func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '.' || r == '/' || r == ':')
	}) {
		if isIdentifierToken(w) {
			out = append(out, w)
		}
	}
	return out
}

// isIdentifierToken —— 只看 ASCII 主体：≥4 个 ASCII 字母/数字/下划线，且不含非 ASCII（中文一律不猜）。
func isIdentifierToken(s string) bool {
	if s == "" {
		return false
	}
	ascii := 0
	for _, r := range s {
		if r > unicode.MaxASCII {
			return false
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			ascii++
		}
	}
	return ascii >= 4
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
