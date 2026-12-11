// family_search.go —— `zerg search` 族：**全设备搜索**（按名 / 按内容），只读。
//
// 为什么单开一族（Mr2109 2026-11-26）：`code find` 是**代码检索**（只认 .go/.sh/.py/.rs 这类件、
// 语义是「代码里在哪」），拿它当全设备搜索会把「非代码件里没有」误报成「没有」——
// 会话 5b67c5 就是这么卡住的（想读 Hermes 源码，试到守卫为止）。
//
// 口径：
//
//	· 根：仓根 + 状态目录 + <state>/readable-roots.txt 里的根（与 fs read 同一套可读根）
//	· 引擎：优先 `rg`（ripgrep，C 实现流式扫），不在盘上 ⇒ 回落 Go 遍历
//	· 预算：--timeout <秒>（缺省 20）；超预算 ⇒ **rc=8 不给结论**（✗ 不冒充「真的没有」）
//	· 只读：零写盘、不落审计、危险档 0
package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const searchDefaultBudgetSecs = 20

// searchSkipDirs —— 遍历跳过表（与 Hermes 的跳过口径对齐：VCS / 依赖 / 构建产物 / 状态目录）。
var searchSkipDirs = map[string]bool{
	".git": true, ".hg": true, ".svn": true,
	"node_modules": true, ".venv": true, "venv": true, "target": true,
	"dist": true, "__pycache__": true, ".cargo": true, ".codegraph": true,
	"zerg-wt": true, ".Trash": true,
}

// searchRoot —— 解析并校验搜索根（必须落在可读根内；系统目录仍拒）。
func searchRoot(inv *invocation, stderr io.Writer) (string, int) {
	p := strings.TrimSpace(inv.flagVal("--path"))
	if p == "" {
		root, rc := fsToolRoot(inv, stderr)
		if rc != exitOK {
			return "", rc
		}
		return root, exitOK
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		fmt.Fprintf(stderr, "%s: --path 解析不出绝对路径：%v ⇒ 2\n", progName, err)
		return "", exitUsage
	}
	_, _, _, _, rc := fsToolResolveAllowedPath(inv, stderr, "", "", "", abs)
	if rc != exitOK {
		fmt.Fprintf(stderr, "%s: 根不在可读根内：%s ⇒ 2\n", progName, abs)
		fmt.Fprintf(stderr, "下一步：把根写进 <状态目录>/readable-roots.txt（一行一根）或设 ZERG_FS_WRITE_EXTRA_ROOTS\n")
		return "", exitUsage
	}
	return abs, exitOK
}

// searchBudgetSecs —— 墙钟预算：--timeout <秒>（缺省 20；-1 = 不限；0 仍按缺省，保持既有校验语义）。
func searchBudgetSecs(inv *invocation) int {
	if !inv.hasFlag("--timeout") {
		return searchDefaultBudgetSecs
	}
	n, err := strconv.Atoi(strings.TrimSpace(inv.flagVal("--timeout")))
	if err != nil || n == 0 {
		return searchDefaultBudgetSecs
	}
	if n < 0 {
		return 0 // 不限
	}
	return n
}

// cmdSearchFiles —— 按**文件名/路径**找件（全设备）。
func cmdSearchFiles(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	if len(inv.args) != 1 {
		fmt.Fprintf(stderr, "用法：zerg search files <片段或 glob> [--path <根>] [--limit <N>] [--timeout <秒>] [--json <字段>]\n")
		return exitUsage
	}
	needle := strings.TrimSpace(inv.args[0])
	if needle == "" {
		fmt.Fprintf(stderr, "%s: 模式为空 ⇒ 2\n", progName)
		return exitUsage
	}
	root, rc := searchRoot(inv, stderr)
	if rc != exitOK {
		return rc
	}
	limit := 200
	if inv.hasFlag("--limit") {
		if n, err := strconv.Atoi(strings.TrimSpace(inv.flagVal("--limit"))); err == nil && n > 0 {
			limit = n
		}
	}
	// ★ 2026-11-26：预算到点**从本函数返回退码**，✗ 不再 os.Exit ——
	//   看门狗 os.Exit 会连宿主进程一起杀（`go test` 里表现为「无声退出、零断言红」）。
	type res struct {
		kind string
		hits []string
		n    int
	}
	done := make(chan res, 1)
	go func() {
		var hits []string
		scanned := 0
		if runtime.GOOS == "darwin" {
			if md, err := exec.LookPath("mdfind"); err == nil {
				args := []string{"-onlyin", root, "-name", needle}
				if strings.ContainsAny(needle, "*?") {
					args = []string{"-onlyin", root, strings.TrimSuffix(strings.TrimPrefix(needle, "*"), "*")}
				}
				out, _ := exec.Command(md, args...).Output()
				sc := bufio.NewScanner(bytes.NewReader(out))
				sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
				for sc.Scan() {
					if p := strings.TrimSpace(sc.Text()); p != "" {
						hits = append(hits, p)
						if len(hits) >= limit {
							break
						}
					}
				}
				if len(hits) > 0 {
					done <- res{kind: "files(mdfind)", hits: hits, n: len(hits)}
					return
				}
			}
		}
		if rg, err := exec.LookPath("rg"); err == nil {
			args := []string{"--files", "--color", "never"}
			for d := range searchSkipDirs {
				args = append(args, "--glob", "!"+d+"/")
			}
			args = append(args, root)
			out, _ := exec.Command(rg, args...).Output()
			sc := bufio.NewScanner(bytes.NewReader(out))
			sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
			for sc.Scan() {
				p := strings.TrimSpace(sc.Text())
				if p == "" {
					continue
				}
				scanned++
				if matchSearchName(needle, p, filepath.Base(p)) {
					hits = append(hits, p)
					if len(hits) >= limit {
						break
					}
				}
			}
			done <- res{kind: "files(rg)", hits: hits, n: scanned}
			return
		}
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if searchSkipDirs[d.Name()] {
					return filepath.SkipDir
				}
				return nil
			}
			scanned++
			if matchSearchName(needle, p, d.Name()) {
				hits = append(hits, p)
				if len(hits) >= limit {
					return io.EOF
				}
			}
			return nil
		})
		done <- res{kind: "files(walk)", hits: hits, n: scanned}
	}()
	var out res
	if sec := searchBudgetSecs(inv); sec > 0 {
		select {
		case out = <-done:
		case <-time.After(time.Duration(sec) * time.Second):
			fmt.Fprintf(stderr, "%s: 搜索超预算（%ds）⇒ **未扫完**，不给结论（rc=8）。缩小 --path / 收窄模式 / 提高 --timeout 再来。\n", progName, sec)
			return exitCodeOf("blocked")
		}
	} else {
		out = <-done
	}
	if len(out.hits) > limit {
		out.hits = out.hits[:limit]
	}
	return renderSearchResult(inv, stdout, stderr, out.kind, root, needle, out.n, len(out.hits), out.hits)
}

// cmdSearchContent —— 按**内容**搜（任意文本件，不限代码类）。
func cmdSearchContent(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	if len(inv.args) != 1 {
		fmt.Fprintf(stderr, "用法：zerg search content <正则> [--path <根>] [--glob <模式>] [--ctx <N>] [--count | --files-only] [--order modified] [--limit <N>] [--offset <N>] [--timeout <秒>] [--json <字段>]\n")
		return exitUsage
	}
	pat := strings.TrimSpace(inv.args[0])
	if pat == "" {
		fmt.Fprintf(stderr, "%s: 正则为空 ⇒ 2\n", progName)
		return exitUsage
	}
	root, rc := searchRoot(inv, stderr)
	if rc != exitOK {
		return rc
	}
	limit := 200
	if inv.hasFlag("--limit") {
		if n, err := strconv.Atoi(strings.TrimSpace(inv.flagVal("--limit"))); err == nil && n > 0 {
			limit = n
		}
	}
	glob := strings.TrimSpace(inv.flagVal("--glob"))
	ctxN := 0
	if inv.hasFlag("--ctx") {
		if n, err := strconv.Atoi(strings.TrimSpace(inv.flagVal("--ctx"))); err == nil && n > 0 {
			ctxN = n
		}
	}
	type res struct {
		kind string
		hits []string
		n    int
	}
	done := make(chan res, 1)
	go func() {
		if rg, err := exec.LookPath("rg"); err == nil {
			args := []string{"--line-number", "--no-heading", "--color", "never", "-m", strconv.Itoa(limit), "-e", pat}
			if ctxN > 0 {
				args = append(args, "-C", strconv.Itoa(ctxN))
			}
			for d := range searchSkipDirs {
				args = append(args, "--glob", "!"+d+"/")
			}
			if glob != "" {
				args = append(args, "--glob", glob)
			}
			args = append(args, root)
			outb, _ := exec.Command(rg, args...).Output()
			var hits []string
			sc := bufio.NewScanner(bytes.NewReader(outb))
			for sc.Scan() {
				if line := strings.TrimSpace(sc.Text()); line != "" {
					hits = append(hits, line)
				}
			}
			done <- res{kind: "content(rg)", hits: hits, n: -1}
			return
		}
		var hits []string
		scanned := 0
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if searchSkipDirs[d.Name()] {
					return filepath.SkipDir
				}
				return nil
			}
			if glob != "" {
				if ok, _ := filepath.Match(glob, d.Name()); !ok {
					return nil
				}
			}
			if info, e := d.Info(); e == nil && info.Size() > 4<<20 {
				return nil
			}
			scanned++
			b, e := os.ReadFile(p)
			if e != nil || bytes.IndexByte(b, 0) >= 0 {
				return nil
			}
			for i, line := range strings.Split(string(b), "\n") {
				if strings.Contains(line, pat) {
					hits = append(hits, fmt.Sprintf("%s:%d:%s", p, i+1, strings.TrimSpace(line)))
					if len(hits) >= limit {
						return io.EOF
					}
				}
			}
			return nil
		})
		done <- res{kind: "content(walk)", hits: hits, n: scanned}
	}()
	var out res
	if sec := searchBudgetSecs(inv); sec > 0 {
		select {
		case out = <-done:
		case <-time.After(time.Duration(sec) * time.Second):
			fmt.Fprintf(stderr, "%s: 搜索超预算（%ds）⇒ **未扫完**，不给结论（rc=8）。缩小 --path / 收窄 --glob / 提高 --timeout 再来。\n", progName, sec)
			return exitCodeOf("blocked")
		}
	} else {
		out = <-done
	}
	return renderSearchResult(inv, stdout, stderr, out.kind, root, pat, out.n, len(out.hits), out.hits)
}

// matchSearchName —— 名字匹配：含 `*`/`?` 当 glob（比 basename 与全路径），否则当子串。
func matchSearchName(needle, full, base string) bool {
	if strings.ContainsAny(needle, "*?[") {
		if ok, _ := filepath.Match(needle, base); ok {
			return true
		}
		if ok, _ := filepath.Match(needle, full); ok {
			return true
		}
		return false
	}
	return strings.Contains(base, needle) || strings.Contains(full, needle)
}

// renderSearchResult —— 统一出口：人面逐行；机器面闭集；零命中 rc=1（「没有」不是错）。
// searchApplyModes —— 照 Hermes `search_files` 的三个面收口：
//
//	--count      只给条数（人面一行「命中 N 条」）；--files-only 去重件名；--order modified 按 mtime 倒序；
//	--offset N   分页（跳过前 N 条）。
func searchApplyModes(inv *invocation, hits []string) (out []string, countOnly, filesOnly bool) {
	countOnly = inv.hasFlag("--count")
	filesOnly = inv.hasFlag("--files-only")
	if inv.hasFlag("--order") && strings.TrimSpace(inv.flagVal("--order")) == "modified" {
		type hv struct {
			line string
			mod  time.Time
		}
		tmp := make([]hv, 0, len(hits))
		for _, h := range hits {
			f := h
			if i := strings.Index(h, ":"); i > 0 {
				f = h[:i]
			}
			var mod time.Time
			if st, err := os.Stat(f); err == nil {
				mod = st.ModTime()
			}
			tmp = append(tmp, hv{line: h, mod: mod})
		}
		sort.SliceStable(tmp, func(i, j int) bool { return tmp[i].mod.After(tmp[j].mod) })
		hits = hits[:0]
		for _, v := range tmp {
			hits = append(hits, v.line)
		}
	}
	if filesOnly {
		seen := map[string]bool{}
		var uniq []string
		for _, h := range hits {
			f := h
			if i := strings.Index(h, ":"); i > 0 {
				f = h[:i]
			}
			if !seen[f] {
				seen[f] = true
				uniq = append(uniq, f)
			}
		}
		hits = uniq
	}
	if inv.hasFlag("--offset") {
		if n, err := strconv.Atoi(strings.TrimSpace(inv.flagVal("--offset"))); err == nil && n > 0 && n < len(hits) {
			hits = hits[n:]
		}
	}
	return hits, countOnly, filesOnly
}

func renderSearchResult(inv *invocation, stdout, stderr io.Writer, kind, root, pat string, scanned, total int, hits []string) int {
	hits, countOnly, filesOnly := searchApplyModes(inv, hits)
	total = len(hits) // 收口后的条数（--count/--files-only/--offset 都算数）
	if countOnly {
		fmt.Fprintf(stdout, "%d\n", total)
		fmt.Fprintf(stderr, "%s: 命中 %d 条（根 %s）\n", progName, total, root)
		if total == 0 {
			return exitFail
		}
		return exitOK
	}
	_ = filesOnly
	if inv.jsonGiven {
		row := map[string]string{
			"kind":    kind,
			"root":    root,
			"pattern": pat,
			"scanned": strconv.Itoa(scanned),
			"hits":    strconv.Itoa(total),
			"result":  strings.Join(hits, "\n"),
		}
		if rc := selectJSON(stdout, stderr, inv, inv.path, inv.fields, row); rc != exitOK {
			return rc
		}
	} else {
		for _, h := range hits {
			fmt.Fprintln(stdout, h)
		}
		if scanned >= 0 {
			fmt.Fprintf(stderr, "%s: 扫了 %d 件 · 命中 %d 条（根 %s）\n", progName, scanned, total, root)
		} else {
			fmt.Fprintf(stderr, "%s: 命中 %d 条（根 %s）\n", progName, total, root)
		}
	}
	if total == 0 {
		fmt.Fprintf(stderr, "%s: 零命中 —— 这不是错，是「没有」（退码 1）；要当错用得自己判\n", progName)
		return exitFail
	}
	return exitOK
}
