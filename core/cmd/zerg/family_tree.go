package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// tree_entry.go —— `task tree ls` / `task tree gc`（片9 命令面）。
//
// 为什么要这两条：工作树建出来以后没有**只读账面**（人在外面看不出有几棵、哪棵是孤儿），
// 也没有清理入口（runTask 的失败路径按 D9/D16 已经不再删树 ⇒ 树会越积越多）。
// 口径：真源 = 树目录里的 `.zerg-tree.json`；孤儿 = 它的任务不在 queue/running 里。

// TreeEntry —— 一棵树的观测项（纯数据，便于单测）。
type TreeEntry struct {
	Name   string `json:"name"`
	TaskID string `json:"task_id"`
	Branch string `json:"branch"`
	State  string `json:"state"`
	Path   string `json:"path"`
	SizeKB int64  `json:"size_kb,omitempty"`
	Orphan bool   `json:"orphan"`
}

// treeRootDir —— <repo>/../zerg-wt（与 api 侧同一口径；ZERG_WT_ROOT 可覆盖，测试用）。
func treeRootDir() string {
	if v := strings.TrimSpace(os.Getenv("ZERG_WT_ROOT")); v != "" {
		return v
	}
	repo := strings.TrimSpace(os.Getenv("ZERG_REPO"))
	if repo == "" {
		if out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output(); err == nil {
			repo = strings.TrimSpace(string(out))
		}
	}
	if repo == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(repo), "zerg-wt")
}

// listTreeEntries —— 读树账（只读；不碰任何文件）。active = 仍然活着的任务 id 集合。
func listTreeEntries(root string, active map[string]bool) []TreeEntry {
	ents, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []TreeEntry
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		te := TreeEntry{Name: e.Name(), Path: dir}
		if b, rerr := os.ReadFile(filepath.Join(dir, ".zerg-tree.json")); rerr == nil {
			var meta struct {
				TaskID string `json:"task_id"`
				Branch string `json:"branch"`
				State  string `json:"state"`
			}
			if json.Unmarshal(b, &meta) == nil {
				te.TaskID, te.Branch, te.State = meta.TaskID, meta.Branch, meta.State
			}
		}
		if te.TaskID == "" {
			te.TaskID = e.Name()
		}
		te.Orphan = !active[te.TaskID]
		out = append(out, te)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// gcCandidates —— 孤儿树（任务已不在 queue/running）。✗ 不碰活任务的树。
func gcCandidates(ents []TreeEntry) []TreeEntry {
	var out []TreeEntry
	for _, e := range ents {
		if e.Orphan {
			out = append(out, e)
		}
	}
	return out
}

// cmdTaskTreeLs —— `zerg task tree ls`：只读账（几棵、谁的、什么状态、是不是孤儿）。
func cmdTaskTreeLs(inv *invocation, stdout, stderr io.Writer) int {
	root := treeRootDir()
	if root == "" {
		fmt.Fprintf(stderr, "%s: 找不到树根（ZERG_REPO/ZERG_WT_ROOT 未设且不在 git 仓内）\n", progName)
		return exitUsage
	}
	ents := listTreeEntries(root, activeTaskIDs())
	if inv.jsonGiven {
		for _, row := range treesToFields(ents) {
			if rc := selectJSON(stdout, stderr, inv, inv.path, inv.fields, row); rc != exitOK {
				return rc
			}
		}
		return exitOK
	}
	if len(ents) == 0 {
		fmt.Fprintf(stdout, "（无工作树 · %s）\n", root)
		return exitOK
	}
	fmt.Fprintf(stdout, "树 %d 棵（孤儿 %d · %s）\n", len(ents), len(gcCandidates(ents)), root)
	for _, e := range ents {
		mark := "  "
		if e.Orphan {
			mark = "🧷"
		}
		fmt.Fprintf(stdout, "  %s %-42s state=%-8s task=%s\n", mark, e.Name, e.State, e.TaskID)
	}
	return exitOK
}

// cmdTaskTreeGc —— `zerg task tree gc [--dry-run | --yes]`：清孤儿树（任务已不在队列/在跑）。
//
// 只删孤儿：活任务的树一律不动（删了它就没地方写产物）。--dry-run 只出计划件。
func cmdTaskTreeGc(inv *invocation, stdout, stderr io.Writer) int {
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	root := treeRootDir()
	if root == "" {
		fmt.Fprintf(stderr, "%s: 找不到树根（ZERG_REPO/ZERG_WT_ROOT 未设且不在 git 仓内）\n", progName)
		return exitUsage
	}
	cands := gcCandidates(listTreeEntries(root, activeTaskIDs()))
	if inv.dryRun {
		fmt.Fprintln(stdout, schedPlanHeader)
		fmt.Fprintf(stdout, "  动作     : %s task tree gc\n", progName)
		fmt.Fprintf(stdout, "  树根     : %s\n", root)
		fmt.Fprintf(stdout, "  将清     : %d 棵孤儿树（活任务的一棵不碰）· 删分支=%v\n", len(cands), inv.hasFlag("--purge-branch"))
		for _, c := range cands {
			fmt.Fprintf(stdout, "    - %s（state=%s）\n", c.Name, c.State)
		}
		fmt.Fprintln(stderr, "（--dry-run：只出计划件 · 零副作用）")
		return exitOK
	}
	if !inv.yes {
		inv.setErr("usage", "yes_required", "缺 --yes")
		fmt.Fprintf(stderr, "%s: `task tree gc` 是 D2 档 —— **缺 --yes ⇒ 不执行**\n", progName)
		return exitUsage
	}
	removed := 0
	for _, c := range cands {
		// 先注销 git worktree（branches 由 .git 管），再删目录
		_ = exec.Command("git", "-C", filepath.Dir(root), "worktree", "remove", "--force", c.Path).Run()
		if err := os.RemoveAll(c.Path); err == nil {
			// 可选：连分支一起删（默认**留着** —— 产物可能还在分支上，删了没法查）
			if inv.hasFlag("--purge-branch") {
				br := c.Branch
				if br == "" {
					br = c.Name
				}
				if out, berr := exec.Command("git", "-C", filepath.Dir(root), "branch", "-D", br).CombinedOutput(); berr != nil {
					fmt.Fprintf(stderr, "%s: 删分支 %s 失败：%v %s\n", progName, br, berr, strings.TrimSpace(string(out)))
				} else {
					fmt.Fprintf(stdout, "   ↳ 分支 %s 已删\n", br)
				}
			}
			removed++
			fmt.Fprintf(stdout, "🧹 清掉 %s（task=%s state=%s）\n", c.Name, c.TaskID, c.State)
		} else {
			fmt.Fprintf(stderr, "%s: 清 %s 失败：%v\n", progName, c.Name, err)
		}
	}
	fmt.Fprintf(stdout, "残留树=%d 已清=%d\n", len(cands)-removed, removed)
	return exitOK
}

// activeTaskIDs —— queue/running 里的任务 id（读状态账；读不到 ⇒ 空集，等于全部当孤儿，故失败时保守返回 nil）。
func activeTaskIDs() map[string]bool {
	path := filepath.Join(statepath.Dir(), "zerg-tasks.json")
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var d struct {
		Queue []struct {
			ID string `json:"id"`
		} `json:"queue"`
		Running map[string]struct {
			ID string `json:"id"`
		} `json:"running"`
	}
	if json.Unmarshal(b, &d) != nil {
		return nil
	}
	act := map[string]bool{}
	for _, t := range d.Queue {
		act[t.ID] = true
	}
	for _, t := range d.Running {
		act[t.ID] = true
	}
	return act
}

// treesToFields —— `--json` 投影。
func treesToFields(ents []TreeEntry) []map[string]string {
	out := make([]map[string]string, 0, len(ents))
	for _, e := range ents {
		out = append(out, map[string]string{
			"name": e.Name, "task_id": e.TaskID, "branch": e.Branch, "state": e.State, "orphan": fmt.Sprintf("%t", e.Orphan),
		})
	}
	return out
}

var _ = time.Now // 保留 time 依赖（年龄列后续接）
