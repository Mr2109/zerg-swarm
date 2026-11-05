package main

// family_repo_diff.go —— `zerg repo diff`：**只读差异原文面**（任务 `task-1793721994696909000` · D1）。
//
// 病（本单要治的那一格）：`repo diffstat` 只给增删行数、`repo uncommitted` 只给件名与分类
// ⇒ 对话改完**看不见自己改了什么**（哪一行改成哪一行），只能手搓 `git diff`，口径各自不同。
// 本命令把「工作区真实改动内容」一次给出，且三档同源：
//
//	① 人面默认档 = unified diff 原文（`--max-lines` 截断 · 截断照实说）
//	② `--stat`    = 逐件摘要（+N/-M），不出原文
//	③ `--json`    = 逐件一格（`path` / `status` / `added` / `removed`），与 ② 同一份取数
//
// 口径（写死在一处 · 禁第二份）：
//
//	· 默认看「工作树 ⟷ 索引」（未暂存）；`--staged` 看「索引 ⟷ HEAD」（已暂存）。
//	· `--file` 可重复，只出点名的件；件必须在仓内（绝对路径 / `..` 出仓 ⇒ 退 2，绝不代读仓外件）。
//	· `--no-renames`：改名按「删 + 增」两件算 —— 件数 / `--numstat` / 原文三面**同一口径**，
//	  两跑逐字同（改名检测会让三面的件数对不上，本版不接）。
//	· 不含量未跟踪件（`git diff` 本就不出它们）：未跟踪件走 `zerg repo uncommitted`；本行在输出里明写。
//	· 只读牙：每条 git 走 `gitRunNoLock`（`--no-optional-locks` ⇒ 连索引刷新都不做）；
//	  写旗标闭集 `repoWriteWords` 命中 ⇒ 拒 2（绝不代跑 `git add` / `git stash` 这类写子命令）。
//
// 退码：0 读到（**无差异也是 0** —— 空 diff 是状态不是错）；2 用法错 / 定不到仓根 / 不是 git 仓；
// 8 git 读不动（`--numstat` 或原文取不到 ⇒ **不给结论**，绝不拿空 diff 冒充「没改」）。

import (
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// repoDiffDefaultMaxLines —— 原文档默认最多出多少行（写死 · 改口径只改这一处）。
const repoDiffDefaultMaxLines = 400

// repoDiffFields —— 行面冻结字段表（`--json` 点得出来的那些）。
// 与 `cmdtable_repo.go` 里 `fields:` 同一份；改这里必须同步改那里（门73 的字段面对拍）。
var repoDiffFields = []string{"path", "status", "added", "removed"}

// repoDiffFile —— 一件的摘要（人面 `--stat` 与 `--json` 都从这里渲染 · 禁两条取数路）。
type repoDiffFile struct {
	path    string
	status  string // git name-status 的 `M` / `A` / `D` / `T`
	added   string // 数字串；二进制件 = "-"（判不了，不拿 0 顶替）
	removed string
}

// cmdRepoDiff —— `repo diff` 的入口（只读 · 三态退码）。
func cmdRepoDiff(inv *invocation, stdout, stderr io.Writer) int {
	// ① 写旗标先拒：`--stash` / `--commit` 这类词别的子命令真认，解析器会静默收下 ⇒ 本命令自己再判一道。
	if hits := repoWriteHits(inv.orig); len(hits) > 0 {
		inv.setErr("usage", "write_flag_refused", "差异面只读 · 写旗标一律拒")
		fmt.Fprintf(stderr, "%s: 拒（退码 2 · 不给结论）：命令行里出现写旗标 %v\n", progName, hits)
		fmt.Fprintf(stderr, "%s: `repo diff` **只读** —— 不写仓内件 / 不建索引 / 不 fetch / 不 stash\n", progName)
		return exitUsage
	}
	if bad := foreignFlag(inv, "--file", "--staged", "--stat", "--max-lines", "--root"); bad != "" {
		inv.setErr("usage", "bad_flag_value", "本命令不认这枚旗标")
		fmt.Fprintf(stderr, "%s: 未知旗标 %q\n", progName, bad)
		fmt.Fprintf(stderr, "See '%s --help'。\n", progName)
		return exitUsage
	}

	root, rc := repoReadRoot(inv, "差异面", stderr)
	if rc != exitOK {
		return rc
	}
	maxLines, rc := repoDiffMaxLines(inv, stderr)
	if rc != exitOK {
		return rc
	}
	files, rc := repoDiffFileArgs(inv, root, stderr)
	if rc != exitOK {
		return rc
	}

	staged := inv.hasFlag("--staged")
	rows, err := repoDiffRows(root, staged, files)
	if err != nil {
		inv.setErr("blocked", "git_status_failed", "git diff 读不到（不给结论）")
		fmt.Fprintf(stderr, "%s: 退码 8（不给结论）：%v\n", progName, err)
		fmt.Fprintf(stderr, "%s: 不拿空 diff 冒充「没改」—— 先确认仓根与 git 面可读\n", progName)
		return exitBlocked
	}

	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		out := make([]map[string]string, 0, len(rows))
		for _, r := range rows {
			out = append(out, map[string]string{
				"path":    r.path,
				"status":  r.status,
				"added":   r.added,
				"removed": r.removed,
			})
		}
		return selectJSONList(stdout, stderr, inv, inv.path, repoDiffFields, out)
	}

	mode := "工作树 ⟷ 索引（未暂存）"
	if staged {
		mode = "索引 ⟷ HEAD（已暂存）"
	}
	fmt.Fprintf(stdout, "zerg repo diff · %s · 仓 %s\n", mode, root)
	fmt.Fprintf(stdout, "口径：unified diff · --no-renames（改名算删+增）· 只读（--no-optional-locks）· 不含未跟踪件（走 `zerg repo uncommitted`）\n")
	if len(files) > 0 {
		fmt.Fprintf(stdout, "限定件（%d）：%s\n", len(files), strings.Join(files, " · "))
	}
	if len(rows) == 0 {
		fmt.Fprintf(stdout, "（无差异 —— 0 件 · 退码 0）\n")
		return exitOK
	}

	if inv.hasFlag("--stat") {
		for _, r := range rows {
			fmt.Fprintf(stdout, "+%s/-%s\t%s\t(%s)\n", r.added, r.removed, r.path, r.status)
		}
	} else {
		patch, err := gitRunNoLock(root, repoDiffGitArgs(staged, files)...)
		if err != nil {
			inv.setErr("blocked", "git_status_failed", "git diff 原文读不到（不给结论）")
			fmt.Fprintf(stderr, "%s: 退码 8（不给结论）：%v\n", progName, err)
			return exitBlocked
		}
		repoDiffPrintPatch(stdout, stderr, patch, maxLines)
	}

	add, del, bins := repoDiffTotals(rows)
	binNote := ""
	if bins > 0 {
		binNote = fmt.Sprintf(" · 二进制 %d 件（增删行数判不了）", bins)
	}
	fmt.Fprintf(stdout, "共 %d 件 · +%d/-%d%s\n", len(rows), add, del, binNote)
	return exitOK
}

// repoReadRoot —— 两条只读面共用：定仓根（`--root` 至多一次）⇒ 用 git 自己认的 toplevel 收口。
// 返回 rc ≠ 0 ⇒ 调用方原样返回（判词已写进 stderr）。
func repoReadRoot(inv *invocation, face string, stderr io.Writer) (string, int) {
	roots := []string{}
	for _, r := range inv.flagVals("--root") {
		if s := strings.TrimSpace(r); s != "" {
			roots = append(roots, s)
		}
	}
	if len(roots) > 1 {
		inv.setErr("usage", "root_repeated", face+"一次只体一仓")
		fmt.Fprintf(stderr, "%s: 拒（退码 2 · 不给结论）：`--root` 给了 %d 次 —— 本命令一次只体一仓（多仓请逐条跑）\n", progName, len(roots))
		return "", exitUsage
	}
	root := repoRoot()
	if len(roots) == 1 {
		root = roots[0]
	}
	if strings.TrimSpace(root) == "" {
		inv.setErr("usage", "repo_root_absent", "定不到仓根（非 git 仓）")
		fmt.Fprintf(stderr, "%s: 退码 2（不给结论）：定不到仓根 —— 当前目录不在 git 仓里，也没给 `--root` / env `ZERG_REPO`\n", progName)
		return "", exitUsage
	}
	// 子目录 / worktree 的 `.git` 是文件 ⇒ 不能只看 `.git` 在不在，一律以 git 自己认的 toplevel 为准。
	top, err := gitRunNoLock(root, "rev-parse", "--show-toplevel")
	if err != nil || strings.TrimSpace(top) == "" {
		inv.setErr("usage", "not_a_git_repo", "不是 git 仓")
		fmt.Fprintf(stderr, "%s: 退码 2（不给结论）：`%s` 不是 git 仓（`git rev-parse --show-toplevel` 不成功）\n", progName, root)
		return "", exitUsage
	}
	return strings.TrimSpace(top), exitOK
}

// repoDiffMaxLines —— `--max-lines` 只收正整数（缺省 400）；坏值 ⇒ 2（不静默退回缺省）。
func repoDiffMaxLines(inv *invocation, stderr io.Writer) (int, int) {
	raw := strings.TrimSpace(inv.flagVal("--max-lines"))
	if raw == "" {
		return repoDiffDefaultMaxLines, exitOK
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		inv.setErr("usage", "bad_limit", "--max-lines 只收正整数")
		fmt.Fprintf(stderr, "%s: 拒（退码 2）：`--max-lines` 只收正整数，实测 %q\n", progName, raw)
		return 0, exitUsage
	}
	return n, exitOK
}

// repoDiffFileArgs —— `--file` 逐条收（可重复 · 去重 · 保序）并做**仓内**判据。
func repoDiffFileArgs(inv *invocation, root string, stderr io.Writer) ([]string, int) {
	var out []string
	seen := map[string]bool{}
	for _, raw := range inv.flagVals("--file") {
		s := strings.TrimSpace(raw)
		if s == "" {
			inv.setErr("usage", "bad_file_path", "`--file` 给了空值")
			fmt.Fprintf(stderr, "%s: 拒（退码 2）：`--file` 给了空值\n", progName)
			return nil, exitUsage
		}
		if filepath.IsAbs(filepath.FromSlash(s)) {
			inv.setErr("usage", "path_outside_repo", "`--file` 只收仓根相对路径")
			fmt.Fprintf(stderr, "%s: 拒（退码 2）：`--file %s` 是绝对路径 —— 只收仓根相对路径\n", progName, s)
			return nil, exitUsage
		}
		rel := filepath.Clean(filepath.FromSlash(s))
		abs := filepath.Join(root, rel)
		if rel == "." || !pathWithinDir(root, abs) {
			inv.setErr("usage", "path_outside_repo", "`--file` 出仓")
			fmt.Fprintf(stderr, "%s: 拒（退码 2）：`--file %s` 出仓了（不在 %s 下）\n", progName, s, root)
			return nil, exitUsage
		}
		key := filepath.ToSlash(rel)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	return out, exitOK
}

// repoDiffGitArgs —— 三条取数面（name-status / numstat / 原文）**同一组前缀**（口径同源的唯一真源）。
func repoDiffGitArgs(staged bool, files []string, extra ...string) []string {
	args := []string{"diff", "--no-color", "--no-ext-diff", "--no-renames"}
	if staged {
		args = append(args, "--cached")
	}
	args = append(args, extra...)
	if len(files) > 0 {
		args = append(args, "--")
		args = append(args, files...)
	}
	return args
}

// repoDiffRows —— 逐件摘要的**唯一取数处**（name-status 定状态 · numstat 定增删）。
func repoDiffRows(root string, staged bool, files []string) ([]repoDiffFile, error) {
	ns, err := gitRunNoLock(root, repoDiffGitArgs(staged, files, "--name-status", "-z")...)
	if err != nil {
		return nil, err
	}
	num, err := gitRunNoLock(root, repoDiffGitArgs(staged, files, "--numstat", "-z")...)
	if err != nil {
		return nil, err
	}
	states := repoDiffParseNameStatus(ns)
	counts := repoDiffParseNumstat(num)
	rows := make([]repoDiffFile, 0, len(states))
	for path, st := range states {
		c := counts[path]
		rows = append(rows, repoDiffFile{path: path, status: st, added: c[0], removed: c[1]})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].path < rows[j].path })
	return rows, nil
}

// repoDiffParseNameStatus —— 解 `--name-status -z`：`<状态>\0<件>\0` 成对（`--no-renames` ⇒ 无第三段）。
func repoDiffParseNameStatus(out string) map[string]string {
	m := map[string]string{}
	f := strings.Split(out, "\x00")
	for i := 0; i+1 < len(f); i += 2 {
		st, path := strings.TrimSpace(f[i]), f[i+1]
		if st == "" || path == "" {
			continue
		}
		m[path] = st
	}
	return m
}

// repoDiffParseNumstat —— 解 `--numstat -z`：每段 `<增>\t<删>\t<件>`（二进制件增删两格是 `-`）。
func repoDiffParseNumstat(out string) map[string][2]string {
	m := map[string][2]string{}
	for _, rec := range strings.Split(out, "\x00") {
		parts := strings.SplitN(rec, "\t", 3)
		if len(parts) != 3 || parts[2] == "" {
			continue
		}
		m[parts[2]] = [2]string{parts[0], parts[1]}
	}
	return m
}

// repoDiffPrintPatch —— 原文档：逐行出，超过 `--max-lines` 截断并在 stderr 照实点名（退码仍 0）。
func repoDiffPrintPatch(stdout, stderr io.Writer, patch string, maxLines int) {
	body := strings.TrimRight(patch, "\n")
	if body == "" {
		fmt.Fprintf(stdout, "（无差异原文 —— 0 行）\n")
		return
	}
	lines := strings.Split(body, "\n")
	if len(lines) > maxLines {
		fmt.Fprintf(stdout, "%s\n", strings.Join(lines[:maxLines], "\n"))
		fmt.Fprintf(stderr, "%s: 截断（退码 0）：差异原文共 %d 行，按 `--max-lines %d` 只出前 %d 行 —— 看全请调大 `--max-lines`\n",
			progName, len(lines), maxLines, maxLines)
		return
	}
	fmt.Fprintf(stdout, "%s\n", body)
}

// repoDiffTotals —— 人面尾行的三个数（数字格求和 · 二进制件单列，不当 0）。
func repoDiffTotals(rows []repoDiffFile) (int, int, int) {
	add, del, bins := 0, 0, 0
	for _, r := range rows {
		a, err1 := strconv.Atoi(r.added)
		d, err2 := strconv.Atoi(r.removed)
		if err1 != nil || err2 != nil {
			bins++
			continue
		}
		add += a
		del += d
	}
	return add, del, bins
}
