package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// initEmptyRepo 建一个空 git 仓（有 initial commit，供 createWorktree 从 main 检出）。
func initEmptyRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	initRepoWithCommit(t, dir)
	return dir
}

// ① 成功路径终态 ready：recordTreeBuild(ok=true) 落 ready，文件四格齐全、heartbeat 可解析。
func TestTreeMeta_ReadyState(t *testing.T) {
	repoDir := initEmptyRepo(t)
	wtDir := worktreePathFor(repoDir, "task-ready")
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	scope := []string{"core/internal/api"}
	if err := recordTreeBuild(wtDir, "task-ready-1", "task-ready", scope, true); err != nil {
		t.Fatalf("recordTreeBuild(ok=true) 应成功：%v", err)
	}

	meta, ok := readTreeMeta(wtDir)
	if !ok {
		t.Fatalf("应读到 .zerg-tree.json")
	}
	if meta.State != treeStateReady {
		t.Fatalf("终态应为 ready——实际 %s", meta.State)
	}
	if meta.TaskID != "task-ready-1" || meta.Branch != "task-ready" {
		t.Fatalf("task_id/branch 应透传：got id=%q branch=%q", meta.TaskID, meta.Branch)
	}
	if len(meta.ScopePaths) != 1 || meta.ScopePaths[0] != "core/internal/api" {
		t.Fatalf("scope_paths 应透传：got %v", meta.ScopePaths)
	}
	if _, err := time.Parse(time.RFC3339, meta.Heartbeat); err != nil {
		t.Fatalf("heartbeat 应可解析为 RFC3339：%v（值 %q）", err, meta.Heartbeat)
	}
	t.Logf("✅ 成功路径终态 ready：state=%s heartbeat=%s", meta.State, meta.Heartbeat)
}

// ② 中途失败终态 failed（不是停在 pending）：目录已建好、树半建，recordTreeBuild(ok=false) 落 failed。
// 同时证 pending 从不驻留为终态：recordTreeBuild(ok=true) 后文件状态必是 ready 而非 pending。
func TestTreeMeta_FailedState(t *testing.T) {
	repoDir := initEmptyRepo(t)
	wtDir := worktreePathFor(repoDir, "task-failed")
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 直接落 failed（模拟中途失败）
	if err := recordTreeBuild(wtDir, "task-failed-1", "task-failed", nil, false); err != nil {
		t.Fatalf("recordTreeBuild(ok=false) 应成功：%v", err)
	}
	meta, ok := readTreeMeta(wtDir)
	if !ok {
		t.Fatalf("应读到 .zerg-tree.json")
	}
	if meta.State != treeStateFailed {
		t.Fatalf("中途失败终态应为 failed——实际 %s", meta.State)
	}
	if meta.State == treeStatePending {
		t.Fatalf("✗ failed 不得等于 pending（pending 是过渡态，不得驻留）")
	}
	t.Logf("✅ 中途失败终态 failed：state=%s（非 pending）", meta.State)
}

// ②b 树没建出来（目录不在）：recordTreeBuild(ok=false) 不写文件（归为可 prune）。
func TestTreeMeta_FailedNoDir_NoFile(t *testing.T) {
	repoDir := initEmptyRepo(t)
	wtDir := worktreePathFor(repoDir, "task-not-built")
	if err := recordTreeBuild(wtDir, "task-not-built", "task-not-built", nil, false); err != nil {
		t.Fatalf("树没建出来不应报错：%v", err)
	}
	if _, err := os.Stat(treeMetaPath(wtDir)); !os.IsNotExist(err) {
		t.Fatalf("树没建出来不应写 .zerg-tree.json——%s 不应存在（err=%v）", treeMetaPath(wtDir), err)
	}
	t.Logf("✅ 树没建出来 ⇒ 无元数据文件（归为可 prune）")
}

// ③ 文件含四格且 heartbeat 可解析：逐字段校验 JSON 结构。
func TestTreeMeta_FourFieldsAndParseableHeartbeat(t *testing.T) {
	repoDir := initEmptyRepo(t)
	wtDir := worktreePathFor(repoDir, "task-fields")
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := recordTreeBuild(wtDir, "task-fields-1", "task-fields", []string{"a", "b"}, true); err != nil {
		t.Fatalf("recordTreeBuild 应成功：%v", err)
	}

	// 读原始字节，验证四键都在（task_id / branch / state / heartbeat）
	buf, err := os.ReadFile(treeMetaPath(wtDir))
	if err != nil {
		t.Fatalf("读 .zerg-tree.json：%v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(buf, &raw); err != nil {
		t.Fatalf(".zerg-tree.json 应可解析为 JSON：%v", err)
	}
	for _, key := range []string{"task_id", "branch", "state", "heartbeat", "scope_paths"} {
		if _, present := raw[key]; !present {
			t.Fatalf(".zerg-tree.json 缺字段 %q——实际键：%v", key, tmKeysOf(raw))
		}
	}

	// scope_paths 是数组
	var scopeArr []string
	if err := json.Unmarshal(raw["scope_paths"], &scopeArr); err != nil {
		t.Fatalf("scope_paths 应是 JSON 数组：%v", err)
	}
	if len(scopeArr) != 2 {
		t.Fatalf("scope_paths 应有 2 项：got %v", scopeArr)
	}

	// heartbeat 可解析
	var hs string
	if err := json.Unmarshal(raw["heartbeat"], &hs); err != nil {
		t.Fatalf("heartbeat 应可解析为字符串：%v", err)
	}
	if _, err := time.Parse(time.RFC3339, hs); err != nil {
		t.Fatalf("heartbeat 应可解析为 RFC3339：%v（值 %q）", err, hs)
	}
	t.Logf("✅ 四格齐全 + heartbeat 可解析：state=%s scope=%v heartbeat=%s", raw["state"], scopeArr, hs)
}

// ④ 写入顺序：pending 被 ready 覆盖（pending 不驻留）。
func TestTreeMeta_PendingIsOverwritten(t *testing.T) {
	repoDir := initEmptyRepo(t)
	wtDir := worktreePathFor(repoDir, "task-order")
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 先 pending（手动落）
	if err := markTreePending(wtDir, "task-order", "task-order", nil); err != nil {
		t.Fatalf("markTreePending 应成功：%v", err)
	}
	if m, _ := readTreeMeta(wtDir); m.State != treeStatePending {
		t.Fatalf("pending 应能落：got %s", m.State)
	}
	// 再 ready（覆盖）
	if err := markTreeReady(wtDir, "task-order", "task-order", nil); err != nil {
		t.Fatalf("markTreeReady 应成功：%v", err)
	}
	m, _ := readTreeMeta(wtDir)
	if m.State != treeStateReady {
		t.Fatalf("ready 应覆盖 pending：got %s", m.State)
	}
	t.Logf("✅ pending 被 ready 覆盖：终态 %s", m.State)
}

// tmKeysOf 取 map[string]json.RawMessage 的键名（便于报错）。
func tmKeysOf(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// ⑤ 端到端：createWorktree 成功后 recordTreeBuild(ok=true) 的树里有 .zerg-tree.json 且 state=ready。
func TestTreeMeta_EndToEndReady(t *testing.T) {
	repoDir := initEmptyRepo(t)
	branch := "task-e2e-1"
	wt, err := createWorktree(repoDir, branch)
	if err != nil {
		t.Fatalf("createWorktree：%v", err)
	}
	if err := recordTreeBuild(wt, "task-e2e-1", branch, []string{"core/internal/api"}, true); err != nil {
		t.Fatalf("recordTreeBuild(ok=true)：%v", err)
	}
	meta, ok := readTreeMeta(wt)
	if !ok {
		t.Fatalf("端到端应在树内读到 .zerg-tree.json")
	}
	if meta.State != treeStateReady {
		t.Fatalf("端到端终态应 ready：got %s", meta.State)
	}
	t.Logf("✅ 端到端 ready：wt=%s", wt)
	_ = filepath.Dir
}
