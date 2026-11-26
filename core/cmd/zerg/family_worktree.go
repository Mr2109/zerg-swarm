package main

// family_worktree.go —— `zerg worktree ls` / `zerg worktree diff <会话>`：**工作树只读面**（工作树隔离第 ⑤ 步）。
//
// 为什么要有它（2026-11-25 事故）：工作树隔离接通后，人得能一眼看见
// 「哪条会话有树 / 领先主干几笔 / 脏了几件 / 改了哪些行」——否则「谁改了什么」只能靠翻文件系统。
//
// 口径：
//   - 只读：只用 `git -C <树> status/rev-parse/rev-list/diff --numstat`，✗ 不写、不删、不合并
//   - 数据源 = 本地 `zerg-wt/` 目录（与 createWorktree 的布局同源：<repo>/../zerg-wt/<branch>）
//   - 空/无树如实说，✗ 不编

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

var worktreeLsFields = []string{"tree", "session", "branch", "ahead", "dirty", "added", "removed"}
var worktreeDiffFields = []string{"path", "added", "removed", "binary"}

// worktreeRootDir —— `<repo>/../zerg-wt`（与 worktreePathFor 同一布局）。
func worktreeRootDir(repo string) string {
	return filepath.Join(filepath.Dir(repo), "zerg-wt")
}

// sessionFromTreeName —— `chat-20261126-004002-9a2c8d` → `chat_20261126_004002_9a2c8d`（可空）。
func sessionFromTreeName(name string) string {
	if !strings.HasPrefix(name, "chat-") {
		return ""
	}
	return strings.ReplaceAll(name, "-", "_")
}

// gitTree —— 在工作树里跑一条只读 git，返回 stdout（失败返空串，✗ 不抛出）。
func gitTree(dir string, args ...string) string {
	out, err := gitRunNoLock(dir, args...)
	if err != nil {
		return ""
	}
	return out
}

// cmdWorktreeLs —— `zerg worktree ls [--json <字段>]`：列有树的会话。
func cmdWorktreeLs(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	repo, rc := repoReadRoot(inv, "工作树面", stderr)
	if rc != exitOK {
		return rc
	}
	root := worktreeRootDir(repo)
	ents, err := os.ReadDir(root)
	if err != nil {
		fmt.Fprintf(stderr, "%s: 没有工作树目录（%s）—— 还没有会话走到写盘\n", progName, root)
		return exitOK
	}
	base := strings.TrimSpace(gitTree(repo, "rev-parse", "--abbrev-ref", "HEAD"))
	if base == "" {
		base = "main"
	}
	rows := make([]map[string]string, 0, len(ents))
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		if strings.TrimSpace(gitTree(dir, "rev-parse", "--is-inside-work-tree")) != "true" {
			continue // 不是有效工作树（残留目录）⇒ 跳过，✗ 不当成一条
		}
		branch := strings.TrimSpace(gitTree(dir, "rev-parse", "--abbrev-ref", "HEAD"))
		ahead := strings.TrimSpace(gitTree(dir, "rev-list", "--count", base+"..HEAD"))
		dirty := 0
		for _, ln := range strings.Split(gitTree(dir, "status", "--porcelain"), "\n") {
			if strings.TrimSpace(ln) != "" {
				dirty++
			}
		}
		added, removed := numstatSums(gitTree(dir, "diff", "--numstat", "HEAD"))
		rows = append(rows, map[string]string{
			"tree":    e.Name(),
			"session": sessionFromTreeName(e.Name()),
			"branch":  branch,
			"ahead":   orZero(ahead),
			"dirty":   strconv.Itoa(dirty),
			"added":   strconv.Itoa(added),
			"removed": strconv.Itoa(removed),
		})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i]["tree"] > rows[j]["tree"] })

	if inv.jsonGiven {
		return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, rows)
	}
	if len(rows) == 0 {
		fmt.Fprintf(stderr, "%s: 没有工作树\n", progName)
		return exitOK
	}
	table := make([][]string, 0, len(rows))
	for _, r := range rows {
		table = append(table, []string{r["session"], r["branch"], r["ahead"], r["dirty"], r["added"], r["removed"]})
	}
	renderRows(stdout, stderr, inv.tty && !inv.plain,
		[]string{"会话", "分支", "领先主干", "脏件", "增", "删"}, table)
	return exitOK
}

// cmdWorktreeDiff —— `zerg worktree diff <会话|树名> [--json <字段>]`：该树逐件增删（相对 HEAD）。
func cmdWorktreeDiff(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	if len(inv.args) == 0 {
		fmt.Fprintf(stderr, "%s: 用法：zerg worktree diff <会话|树名>\n", progName)
		return exitUsage
	}
	repo, rc := repoReadRoot(inv, "工作树面", stderr)
	if rc != exitOK {
		return rc
	}
	target := strings.TrimSpace(inv.args[0])
	dir := filepath.Join(worktreeRootDir(repo), target)
	if _, err := os.Stat(dir); err != nil {
		// 也接受会话号（下划线）⇒ 换成树名（连字符）
		alt := strings.ReplaceAll(target, "_", "-")
		if d2 := filepath.Join(worktreeRootDir(repo), alt); d2 != dir {
			if _, err2 := os.Stat(d2); err2 == nil {
				dir = d2
			} else {
				fmt.Fprintf(stderr, "%s: 没有这条会话的工作树（找过 %s）\n", progName, target)
				return exitOK
			}
		} else {
			fmt.Fprintf(stderr, "%s: 没有这条会话的工作树（找过 %s）\n", progName, target)
			return exitOK
		}
	}

	rows := make([]map[string]string, 0, 16)
	totalA, totalR := 0, 0
	for _, ln := range strings.Split(gitTree(dir, "diff", "--numstat", "HEAD"), "\n") {
		parts := strings.SplitN(strings.TrimSpace(ln), "\t", 3)
		if len(parts) != 3 {
			continue
		}
		a, r, bin := parts[0], parts[1], "false"
		if a == "-" || r == "-" {
			bin, a, r = "true", "0", "0"
		}
		if n, err := strconv.Atoi(a); err == nil {
			totalA += n
		}
		if n, err := strconv.Atoi(r); err == nil {
			totalR += n
		}
		rows = append(rows, map[string]string{"path": parts[2], "added": a, "removed": r, "binary": bin})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i]["path"] < rows[j]["path"] })

	if inv.jsonGiven {
		return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, rows)
	}
	if len(rows) == 0 {
		fmt.Fprintf(stderr, "%s: 该树相对 HEAD 没有改动\n", progName)
		return exitOK
	}
	table := make([][]string, 0, len(rows))
	for _, r := range rows {
		table = append(table, []string{r["path"], r["added"], r["removed"], r["binary"]})
	}
	renderRows(stdout, stderr, inv.tty && !inv.plain, []string{"件", "增", "删", "二进制"}, table)
	fmt.Fprintf(stderr, "%s: 合计 +%d / -%d（%d 件）\n", progName, totalA, totalR, len(rows))
	return exitOK
}

// numstatSums —— 从 `git diff --numstat` 原文求 (增, 删) 总和。
func numstatSums(out string) (int, int) {
	a, r := 0, 0
	for _, ln := range strings.Split(out, "\n") {
		parts := strings.SplitN(strings.TrimSpace(ln), "\t", 3)
		if len(parts) != 3 {
			continue
		}
		if n, err := strconv.Atoi(parts[0]); err == nil {
			a += n
		}
		if n, err := strconv.Atoi(parts[1]); err == nil {
			r += n
		}
	}
	return a, r
}

// orZero —— 空串当 "0"（git 未给数时别把空格子印出来）。
func orZero(s string) string {
	if strings.TrimSpace(s) == "" {
		return "0"
	}
	return s
}

// chatWorktreeBranchForName —— `chat_20261126_004002_9a2c8d` → `chat-20261126-004002-9a2c8d`。
// 命名只在一处拼（与 core/internal/api 的 worktreeBranchName 同形），✗ 别在调用点手拼。
func chatWorktreeBranchForName(sid string) string {
	s := strings.TrimPrefix(strings.TrimSpace(sid), "chat_")
	return "chat-" + strings.ReplaceAll(s, "_", "-")
}

// worktreeDryRun —— 判 `--dry-run`（全局旗标）。
//
// ★ 教训（2026-11-26 实测踩到）：只用 `inv.hasFlag("--dry-run")` 判不到 —— 该旗标被全局解析器
//
//	收走，命令里拿到的是**无横线**形态或根本不落 inv ⇒ 预演变成真合（把 main 合脏了一次，已回滚）。
//	故三路都认：带横线 · 不带横线 · 原始 argv 里出现（宁可多认，✗ 不许把「预演」误判成「真合」）。
func worktreeDryRun(inv *invocation) bool {
	if inv.hasFlag("--dry-run") || inv.hasFlag("dry-run") {
		return true
	}
	for _, a := range os.Args[1:] {
		if a == "--dry-run" {
			return true
		}
	}
	return false
}

// cmdWorktreeMerge —— `zerg worktree merge <会话|树名> [--dry-run]`：把某条会话的工作树**合进主干**。
//
// 为什么要有它（2026-11-26 拍）：工作树的产出只有在**主树**上才算数；没有合流手段时，
// 子会话写完只能人工抄进主树（④ 那次就是这么干的），闸口形同虚设。
//
// 铁律：
//   - 只许**主树会话/人**调用；子会话里调会被 chat 层写旗标闸先拒（merge→主干已拦）
//   - 前置：树干净（dirty=0）且领先主干 > 0；否则拒执并说明（✗ 不自动 stash/清理）
//   - 冲突即停：`git merge` 非零 ⇒ 报冲突件，**不自动解**、不回滚（留现场给人）
//   - `--dry-run`：只算不合
func cmdWorktreeMerge(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	if len(inv.args) == 0 {
		fmt.Fprintf(stderr, "%s: 要给会话 id（chat_…）或树名（chat-…）\n", progName)
		return exitUsage
	}
	repo, rc := repoReadRoot(inv, "工作树合并面", stderr)
	if rc != exitOK {
		return rc
	}
	name := strings.TrimSpace(inv.args[0])
	if sid := sessionFromTreeName(name); sid != "" {
		name = sid
	}
	branch := name
	if strings.HasPrefix(name, "chat_") {
		branch = chatWorktreeBranchForName(name)
	}
	dir := filepath.Join(worktreeRootDir(repo), branch)
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		fmt.Fprintf(stderr, "%s: 没有这棵树（%s）—— 用 `zerg worktree ls` 看有哪些\n", progName, dir)
		return exitUsage
	}
	if dirty := strings.TrimSpace(gitTree(dir, "status", "--porcelain")); dirty != "" {
		n := len(strings.Split(dirty, "\n"))
		fmt.Fprintf(stderr, "%s: 拒合[worktree_dirty]：%s 还有 %d 件未提交的改动 —— 先在该树里 commit（✗ 不自动 stash）\n", progName, branch, n)
		return exitFail
	}
	base := strings.TrimSpace(gitTree(repo, "rev-parse", "--abbrev-ref", "HEAD"))
	if base == "" {
		base = "main"
	}
	ahead, _ := strconv.Atoi(strings.TrimSpace(gitTree(repo, "rev-list", "--count", base+".."+branch)))
	if ahead <= 0 {
		fmt.Fprintf(stderr, "%s: 拒合[worktree_empty]：%s 相对 %s 领先 0 笔 —— 没有内容可合\n", progName, branch, base)
		return exitFail
	}
	stat := strings.TrimSpace(gitTree(repo, "diff", "--numstat", base+"..."+branch))
	if worktreeDryRun(inv) {
		fmt.Fprintf(stdout, "预演（✗ 未合）：%s → %s · 将合入 %d 笔\n", branch, base, ahead)
		if stat != "" {
			fmt.Fprintln(stdout, stat)
		}
		return exitOK
	}
	// ★ GAP-20261126-10：D3 不可逆（改主干历史）⇒ 确认档闸 fail-closed（缺 --yes 拒执）
	if rc := writeGuardYes(inv, stderr); rc != exitOK {
		return rc
	}
	msg := fmt.Sprintf("merge(worktree): %s → %s（工作树合流 · 人签）", branch, base)
	out, err := gitRunNoLock(repo, "merge", "--no-ff", "-m", msg, branch)
	if err != nil {
		fmt.Fprintf(stderr, "%s: 合流失败[worktree_merge_conflict]：%v\n%s\n", progName, err, out)
		fmt.Fprintf(stderr, "现场留在主树，请人工看 `git status`（✗ 不自动解冲突、不回滚）\n")
		return exitFail
	}
	fmt.Fprintf(stdout, "已合流：%s → %s · %d 笔\n", branch, base, ahead)
	if stat != "" {
		fmt.Fprintln(stdout, stat)
	}
	return exitOK
}
