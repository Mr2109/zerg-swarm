// family_task_workspace.go —— `zerg task workspace <id>`（GAP-20261110-01）
//
// 病：复合任务的 plan / feed / review / 回执 / 补丁 / 日志 / 取证全混在
// `~/.zerg/state/flow-run` 一个目录里（实测 26 件分属 6+ 任务），事后无法按任务归属。
//
// 本命令给每条任务一个**独立工作目录**：`<状态目录>/tasks/<task-id>/`。
// 规则（与 `task show` 同族口径，✗ 不自造一套）：
//   - 任务 id 必须在库里（走 /api/tasks 同一取数面）；没有 ⇒ 退码 1（同 `task show` 的 task_not_found）
//   - 已存在 ⇒ 直接打印，不报错（幂等）
//   - `--dry-run` ⇒ 只报将建在哪，零落盘
//   - `task-` 前缀的无前缀容忍同 `task show`（给 19 位数字自动补前缀，并在 stderr 点名）
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// taskWorkspaceDir —— 任务工作目录的唯一真源（改口径只改这一处）。
func taskWorkspaceDir(id string) string {
	return filepath.Join(statepath.Dir(), "tasks", id)
}

func cmdTaskWorkspace(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) == 0 {
		fmt.Fprintf(stderr, "%s: `task workspace` 要一个任务 id\n", progName)
		fmt.Fprintf(stderr, "先看队列: %s task ls\n", progName)
		inv.setErr("usage", "missing_target", "缺任务 id")
		return exitUsage
	}
	want := inv.args[0]
	match := want
	if taskBareNumericID(want) {
		match = "task-" + want
	}

	c := newClient()
	var resp jsonObj
	if rc := fetchInv(inv, c, "/api/tasks", &resp, stderr); rc != exitOK {
		return rc
	}
	found := false
	for _, it := range asList(resp["tasks"]) {
		o := asObj(it)
		if o == nil || cell(o["id"]) != match {
			continue
		}
		found = true
		break
	}
	if !found {
		fmt.Fprintf(stderr, "%s: 队列里没有任务 %q\n", progName, want)
		fmt.Fprintf(stderr, "  查任务 : `%s task ls`（队列里现有哪些 id · 本命令**只查**不建任务）\n", progName)
		inv.setErr("failed", "task_not_found", "队列里没有这个任务 id")
		return exitFail
	}
	if match != want {
		fmt.Fprintf(stderr, "%s: 已按 %s 命中（你给的是 %q · `task-` 前缀已自动补全）\n", progName, match, want)
	}

	dir := taskWorkspaceDir(match)
	if inv.dryRun {
		fmt.Fprintf(stdout, "%s: 将建工作目录 %s（--dry-run · 零落盘）\n", progName, dir)
		return exitOK
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintf(stderr, "%s: 建工作目录失败: %v\n", progName, err)
		inv.setErr("failed", "mkdir_failed", err.Error())
		return exitFail
	}
	fmt.Fprintln(stdout, dir)
	return exitOK
}
