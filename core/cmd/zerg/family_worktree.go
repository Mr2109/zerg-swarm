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
