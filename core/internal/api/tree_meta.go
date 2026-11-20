package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// ============ 工作树自描述元数据（在建 / 建废 / 好了 三态可分）============
// v2.5.5 追加 —— git worktree 没有 creating 态：注册表项（Task.WorktreePath）与
// 树内反向指针之间缺一条「提交协议」。被 kill 在半路只能归为可 prune，分不出
// 「在建」与「建废」。本件解决：每棵树写 .zerg-tree.json，用 state 字段标记三态：
//
//	pending —— 树刚建、元数据落了一半（一切就绪前的过渡态）
//	ready   —— 一切就绪（最后才覆盖成）
//	failed  —— 中途失败（不是停在 pending）
//
// 写入顺序铁律：
//	1. 建树前或刚建好先写 state=pending
//	2. 一切就绪后最后才覆盖成 state=ready
//	3. 中途失败写 state=failed（绝不能停在 pending）
//
// 读树面（worktree_path / worktree_exists 之外）读这个文件即可分三态。

// TreeMeta 工作树自描述元数据（落盘为 .zerg-tree.json，与 git worktree 同目录）。
type TreeMeta struct {
	TaskID     string   `json:"task_id"`
	Branch     string   `json:"branch"`
	State      string   `json:"state"` // pending | ready | failed
	Heartbeat  string   `json:"heartbeat"`
	ScopePaths []string `json:"scope_paths"`
}

// treeMetaState 合法态（闭集，写面只认这三个值）。
const (
	treeStatePending = "pending"
	treeStateReady   = "ready"
	treeStateFailed  = "failed"
)

// treeMetaFile —— 工作树自描述元数据文件名（落盘于 worktree 根目录）。
const treeMetaFile = ".zerg-tree.json"

// treeMetaPath —— .zerg-tree.json 在给定 worktree 里的绝对路径。
func treeMetaPath(wtDir string) string {
	return filepath.Join(wtDir, treeMetaFile)
}

// treeMetaNow —— 当前 UTC 时间（RFC3339），用于 heartbeat。
func treeMetaNow() string {
	return time.Now().UTC().Format(time.RFC3339)
}

// writeTreeMeta 把 TreeMeta 原子落到 wtDir/.zerg-tree.json（写临时文件再 rename，防半截）。
func writeTreeMeta(wtDir string, meta TreeMeta) error {
	meta.Heartbeat = treeMetaNow()
	buf, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	buf = append(buf, '\n')
	tmp := treeMetaPath(wtDir) + ".tmp"
	if err := os.WriteFile(tmp, buf, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, treeMetaPath(wtDir)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// markTreePending —— 树刚建好（或建树前）落 pending。调用方在 createWorktree 成功后立刻调它。
// 这是「在建」态的唯一落点：pending 永远不是终态——ready/failed 覆盖之。
func markTreePending(wtDir, taskID, branch string, scopePaths []string) error {
	return writeTreeMeta(wtDir, TreeMeta{
		TaskID:     taskID,
		Branch:     branch,
		State:      treeStatePending,
		ScopePaths: scopePaths,
	})
}

// markTreeReady —— 一切就绪后**最后**才覆盖成 ready（终态之一）。
func markTreeReady(wtDir, taskID, branch string, scopePaths []string) error {
	return writeTreeMeta(wtDir, TreeMeta{
		TaskID:     taskID,
		Branch:     branch,
		State:      treeStateReady,
		ScopePaths: scopePaths,
	})
}

// markTreeFailed —— 中途失败写 failed（终态之二）。✗ 绝不允许停在 pending。
func markTreeFailed(wtDir string) error {
	// 读已有 meta 保留 task_id/branch/scope_paths（失败时树可能已建好、pending 已落）。
	var meta TreeMeta
	if buf, err := os.ReadFile(treeMetaPath(wtDir)); err == nil {
		_ = json.Unmarshal(buf, &meta)
	}
	meta.State = treeStateFailed
	return writeTreeMeta(wtDir, meta)
}

// readTreeMeta —— 读 wtDir/.zerg-tree.json（文件缺省 ⇒ 返回 false，表示无元数据）。
func readTreeMeta(wtDir string) (TreeMeta, bool) {
	var meta TreeMeta
	buf, err := os.ReadFile(treeMetaPath(wtDir))
	if err != nil {
		return meta, false
	}
	if err := json.Unmarshal(buf, &meta); err != nil {
		return meta, false
	}
	return meta, true
}

// recordTreeBuild —— 工作树元数据收口（写面三态的唯一入口）。
//
//	success（ok==true）：先 pending 后覆盖 ready（pending 永远不驻留）。
//	failure（ok==false）：树已半建（目录在）⇒ failed；树没建出来（目录不在）⇒ 不写（归为可 prune）。
//
// ★ 绝不允许 pending 驻留为终态：ready/failed 必覆盖之。
func recordTreeBuild(wtDir, taskID, branch string, scopePaths []string, ok bool) error {
	if !ok {
		if _, err := os.Stat(wtDir); os.IsNotExist(err) {
			return nil // 树没建出来，无文件可写——归为可 prune
		}
		return markTreeFailed(wtDir)
	}
	_ = markTreePending(wtDir, taskID, branch, scopePaths) // pending 是过渡态，立刻被 ready 覆盖
	return markTreeReady(wtDir, taskID, branch, scopePaths)
}

// markTreeOrphan —— 把树元数据标成 orphan（保留其它字段；读不到就建一份最小的）。
func markTreeOrphan(wtDir, reason string) error {
	meta, ok := readTreeMeta(wtDir)
	if !ok {
		meta = TreeMeta{TaskID: filepath.Base(wtDir), Branch: filepath.Base(wtDir)}
	}
	meta.State = "orphan"
	return writeTreeMeta(wtDir, meta)
}

// readTreeMetaState —— 取 (state, heartbeat)；读不到返回 ("", 零值)。
func readTreeMetaState(wtDir string) (string, time.Time) {
	m, ok := readTreeMeta(wtDir)
	if !ok {
		return "", time.Time{}
	}
	var hb time.Time
	if m.Heartbeat != "" {
		if t, perr := time.Parse(time.RFC3339, m.Heartbeat); perr == nil {
			hb = t
		}
	}
	return m.State, hb
}
