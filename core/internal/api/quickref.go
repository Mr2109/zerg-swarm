// quickref.go —— 步提示的「落点速查」自动注入（2026-12-14 · Mr2109 拍 · 治本）。
//
// 病（实测 task-1797256528066066000 第 1 步 = 33 次工具调用、67 条消息）：模型每步从零开始
// 找落点，一次只问一个：zerg code find → code show → find → show …… 22 次在查，真正干活没几次。
//
// 治：步开跑前由系统按「步文本 + 任务描述 + scope_paths」抽关键词，扫仓里相关件，给出
// 声明行（func/type/const/var）件:行 速查（上限 1.5k 字，只当线索、以现盘为准）；同时在句尾
// 教它批量读（cmdCodeShowBatch 已支持一次多件/多段）。查不到 ⇒ 不注入（旧任务行为不变）。
package api

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	refIdentRe = regexp.MustCompile(`[A-Za-z][A-Za-z0-9_]{3,}`)
	refFileRe  = regexp.MustCompile(`[A-Za-z][A-Za-z0-9_]*(?:\.[A-Za-z][A-Za-z0-9_]*)+`)
	refStop    = map[string]bool{
		"task": true, "with": true, "this": true, "that": true, "from": true, "then": true,
		"code": true, "file": true, "steps": true, "step": true, "make": true, "will": true,
		"have": true, "text": true, "true": true, "false": true, "only": true,
		"must": true, "into": true, "such": true, "when": true, "what": true, "your": true,
		"json": true, "func": true, "type": true, "const": true, "return": true, "error": true,
		"http": true, "string": true, "bool": true, "int64": true, "golang": true,
		"zerg": true, "core": true, "internal": true, "test": true, "tests": true,
	}
	quickRefCache   = map[string]string{}
	quickRefCacheMu sync.Mutex
)

// refKeywords —— 从文本里抽「值得拿去搜仓」的标识符/件名（最多 5 枚，先 CamelCase/带下划线/带点）。
func refKeywords(text string) []string {
	seen := map[string]bool{}
	var idents, files []string
	for _, m := range refIdentRe.FindAllString(text, -1) {
		if len(m) < 4 || refStop[strings.ToLower(m)] || seen[m] {
			continue
		}
		seen[m] = true
		isCamel := strings.ToLower(m[:1]) != m[:1] || strings.Contains(m, "_") || strings.Contains(m, ".")
		if isCamel {
			idents = append(idents, m)
		}
	}
	for _, m := range refFileRe.FindAllString(text, -1) {
		if len(m) < 5 || seen[m] || strings.HasSuffix(m, ".go") == false && !strings.Contains(m, ".") {
			continue
		}
		if !strings.HasSuffix(m, ".go") && !strings.HasSuffix(m, ".rs") && !strings.HasSuffix(m, ".json") && !strings.HasSuffix(m, ".toml") && !strings.HasSuffix(m, ".md") {
			continue
		}
		seen[m] = true
		files = append(files, m)
	}
	sort.Strings(idents)
	sort.Strings(files)
	out := append(files, idents...)
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}

// quickRefText —— 生成「落点速查」块（为空 = 不注入）。
func quickRefText(task *Task, idx int) string {
	if task == nil || idx < 0 || idx >= len(task.Steps) {
		return ""
	}
	text := task.Description + "\n" + task.Steps[idx].Label() + "\n" + strings.Join(task.ScopePaths, "\n")
	kws := refKeywords(text)
	if len(kws) == 0 {
		return ""
	}
	root := worktreeRepoRoot()
	if root == "" {
		return ""
	}
	// ★ 2026-12-15（GAP-20261215-01）：任务涉及 cmd/zerg 命令面时，附「同族真实范例」
	//   （参数尾巴解析 / 注册行 / 报错写法），防模型臆造 inv.flagJSON 这类不存在的 API。
	cliHint := strings.Contains(text, "cmdtable") || strings.Contains(text, "cmd/zerg")
	key := root + "|" + strings.Join(kws, ",") + fmt.Sprintf("|cli=%v", cliHint)
	quickRefCacheMu.Lock()
	if v, ok := quickRefCache[key]; ok {
		quickRefCacheMu.Unlock()
		return v
	}
	quickRefCacheMu.Unlock()

	t0 := time.Now()
	hits, files := scanQuickRef(root, kws)
	if cliHint {
		hits = append(hits, cliExampleHits(root)...)
	}
	var b strings.Builder
	if len(hits) == 0 {
		b.WriteString("（速查：未在仓内找到 " + strings.Join(kws, " / ") + " 的落点 ⇒ 用 zerg code find 再找）\n")
	} else {
		for _, h := range hits {
			if b.Len()+len(h) > 1500 {
				break
			}
			b.WriteString(h)
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "（速查：%d 件 / %d 行 · 关键词 %s · 耗时 %dms）\n",
			files, len(hits), strings.Join(kws, " "), time.Since(t0).Milliseconds())
	}
	b.WriteString("要读全文就一次点名多件/多段：`zerg code show <件>:<起>-<止> <件2>:<起>-<止>`（✗ 一件一件 find）\n")
	if cliHint {
		// ★ 2026-12-15（③ 注册判据模板 · GAP-20261214 系列）：写 CLI 必须注册进 cmdtable，并在判据里点注册面。
		b.WriteString("改命令面 ⇒ 必须①注册进 core/cmd/zerg/cmdtable_cocoon.go（path/kind/summary/usage/args/arity/fields/endpoint/run）；②step-check 带一条注册面判据（例：`grep -q '\"<动作>\"' core/cmd/zerg/cmdtable_cocoon.go`）；③go build ./... 必跑，不是只跑单测\n")
	}
	out := b.String()
	quickRefCacheMu.Lock()
	if len(quickRefCache) > 256 {
		quickRefCache = map[string]string{}
	}
	quickRefCache[key] = out
	quickRefCacheMu.Unlock()
	return out
}

// scanQuickRef —— 扫 core/ 与 ui/ 下的源码，收「声明行含关键词」的件:行（最多 3 件 / 14 行）。
func scanQuickRef(root string, kws []string) ([]string, int) {
	var hits []string
	filesHit := map[string]bool{}
	scanned := 0
	for _, sub := range []string{"core", "ui/src"} {
		dir := filepath.Join(root, sub)
		_ = filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			if fi.IsDir() {
				base := fi.Name()
				if base == ".git" || base == "vendor" || base == "node_modules" || base == "testdata" || base == "target" {
					return filepath.SkipDir
				}
				return nil
			}
			if len(hits) >= 14 || len(filesHit) >= 3 {
				return filepath.SkipAll
			}
			ext := strings.ToLower(filepath.Ext(p))
			if ext != ".go" && ext != ".rs" {
				return nil
			}
			if strings.HasSuffix(p, "_test.go") || fi.Size() > 128*1024 {
				return nil
			}
			f, err := os.Open(p)
			if err != nil {
				return nil
			}
			defer f.Close()
			scanned++
			rel, _ := filepath.Rel(root, p)
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 0, 64*1024), 256*1024)
			ln := 0
			var decls []string
			for sc.Scan() {
				ln++
				line := sc.Text()
				t := strings.TrimSpace(line)
				isDecl := strings.HasPrefix(t, "func ") || strings.HasPrefix(t, "type ") ||
					strings.HasPrefix(t, "const ") || strings.HasPrefix(t, "var ") ||
					strings.HasPrefix(t, "pub fn ") || strings.HasPrefix(t, "pub struct ") ||
					strings.HasPrefix(t, "pub enum ")
				if !isDecl {
					continue
				}
				for _, kw := range kws {
					if strings.Contains(line, kw) {
						if len(line) > 120 {
							line = line[:120] + "…"
						}
						decls = append(decls, fmt.Sprintf("  %s:%d  %s", rel, ln, strings.TrimSpace(line)))
						break
					}
				}
			}
			if len(decls) > 0 {
				filesHit[rel] = true
				if len(decls) > 5 {
					decls = decls[:5]
				}
				hits = append(hits, decls...)
			}
			return nil
		})
	}
	return hits, len(filesHit)
}

// cliExampleHits —— 从现盘真实代码里摘「同族范例」行（cmd/zerg 命令面惯例，防臆造 API）。
func cliExampleHits(root string) []string {
	type probe struct{ rel, needle, label string }
	probes := []probe{
		{"core/cmd/zerg/family_cocoon_tree.go", "inv.orig", "参数尾巴（--json/参数都从 inv.orig 尾巴解析；*invocation 没有 flagJSON 字段）"},
		{"core/cmd/zerg/cmdtable_cocoon.go", `path:     []string{"cocoon"`, "注册样例（cmdtable 条目）"},
		{"core/cmd/zerg/family_cocoon_tree.go", "inv.setErr(", "错误上报（exitBlocked=8 要给 inv.setErr）"},
	}
	var out []string
	for _, p := range probes {
		ln, line, ok := quickRefFindLine(filepath.Join(root, p.rel), p.needle)
		if !ok {
			continue
		}
		line = strings.TrimSpace(line)
		if len(line) > 120 {
			line = line[:120] + "…"
		}
		out = append(out, fmt.Sprintf("  范例（%s）: %s:%d  %s", p.label, p.rel, ln, line))
	}
	return out
}

// quickRefFindLine —— 找文件里第一条含 needle 的行（1-based）。
func quickRefFindLine(path, needle string) (int, string, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, "", false
	}
	for i, l := range strings.Split(string(data), "\n") {
		if strings.Contains(l, needle) {
			return i + 1, l, true
		}
	}
	return 0, "", false
}
