package api

// task_state_truth_test.go —— 缺口 `GAP-20260926-18` 第一步（只读投影）的判据。
//
// 三条牙：
//   〔甲〕词表映射：`failed ⇒ dead`（退出状态的词不是状态机的词）· `paused ⇒ queued` · 认不出的 ⇒ unknown（✗ 不猜）
//   〔乙〕产物面（方案 A）：`result.json`/报告/`work` 非空 ⇒ true；**只有 `audit.jsonl`/`logs` ⇒ false**
//        （那两件任务一开始就有，拿来判「做完了」会恒真 —— 本项目的永真判据红线）
//   〔丙〕矛盾面：`status=queued` 且产物已在盘 ⇒ `status_conflict=true` 且原因点名；
//        内存态 ⟷ 台账态不一致 ⇒ 同样报矛盾；两者都不成立 ⇒ 不报（✗ 不许一见任务就报）

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIssueStatusVocabulary(t *testing.T) {
	cases := map[string]string{
		"queued":        "queued",
		"done":          "done",
		"failed":        "dead",   // 退出状态的词 ⇒ 终态
		"cancelled":     "dead",   // 取消也是终态
		"paused":        "queued", // 暂停 = 还没做完
		"waiting_retry": "retry",
		"":              "unknown",
		"胡说":            "unknown",
	}
	for in, want := range cases {
		if got := issueStatusOf(in); got != want {
			t.Errorf("issueStatusOf(%q) = %q，want %q", in, got, want)
		}
	}
	// 10 值原样回传（✗ 不要「顺便规范化」）
	for v := range issueVocab {
		if got := issueStatusOf(v); got != v {
			t.Errorf("词表内的 %q 被改写成 %q", v, got)
		}
	}
}

func TestTaskArtifactState(t *testing.T) {
	dir := t.TempDir()

	if ok, which := taskArtifactState(dir); ok {
		t.Fatalf("空目录必须无产物（实得 ok=%v which=%q）", ok, which)
	}

	// ★ 只有 audit.jsonl + logs/ ⇒ 仍然无产物（任务一开始就有）
	if err := os.WriteFile(filepath.Join(dir, "audit.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "logs", "run.log"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, which := taskArtifactState(dir); ok {
		t.Fatalf("只有 audit.jsonl/logs 不许算产物（实得 which=%q）—— 那会变成恒真判据", which)
	}

	// 报告在盘 ⇒ 有产物
	if err := os.WriteFile(filepath.Join(dir, "internal-task-report.md"), []byte("# done"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, which := taskArtifactState(dir); !ok || which != "internal-task-report.md" {
		t.Fatalf("报告在盘必须算产物（实得 ok=%v which=%q）", ok, which)
	}

	// 换成 work/ 非空
	dir2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir2, "work"), 0o755); err != nil {
		t.Fatal(err)
	}
	if ok, _ := taskArtifactState(dir2); ok {
		t.Fatal("空 work/ 不许算产物")
	}
	if err := os.WriteFile(filepath.Join(dir2, "work", "out.txt"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, which := taskArtifactState(dir2); !ok || which != "work/" {
		t.Fatalf("work/ 非空必须算产物（实得 ok=%v which=%q）", ok, which)
	}
}

func TestAnnotateTaskStateTruth(t *testing.T) {
	stateDir := t.TempDir()
	taskRoot := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", stateDir)
	t.Setenv("ZERG_TASK_ROOT", taskRoot)

	// 台账：t1 = done，t2 = failed，t3 缺席
	ledger := map[string]any{
		"queue": []any{}, "running": []any{}, "waiting": []any{},
		"history": []any{
			map[string]any{"id": "t1", "status": "done"},
			map[string]any{"id": "t2", "status": "failed"},
		},
	}
	raw, _ := json.Marshal(ledger)
	if err := os.WriteFile(filepath.Join(stateDir, "zerg-tasks.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}

	// t1：内存态 queued + 产物已在盘 ⇒ 矛盾（缺口原文那一句）
	d1 := filepath.Join(taskRoot, "t1")
	if err := os.MkdirAll(d1, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d1, "result.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	// t2：内存态 failed（→dead）与台账 failed（→dead）一致，且无产物 ⇒ 不矛盾
	d2 := filepath.Join(taskRoot, "t2")
	if err := os.MkdirAll(d2, 0o755); err != nil {
		t.Fatal(err)
	}
	// t3：内存态 queued、台账缺席、无产物 ⇒ 不矛盾
	d3 := filepath.Join(taskRoot, "t3")
	if err := os.MkdirAll(d3, 0o755); err != nil {
		t.Fatal(err)
	}

	tasks := []*Task{
		{ID: "t1", Status: "queued"},
		{ID: "t2", Status: "failed"},
		{ID: "t3", Status: "queued"},
	}
	annotateTaskStateTruth(tasks)

	if !tasks[0].ArtifactPresent || !tasks[0].StatusConflict {
		t.Errorf("t1 必须报「queued 但产物已在盘」（artifact=%v conflict=%v reason=%q）",
			tasks[0].ArtifactPresent, tasks[0].StatusConflict, tasks[0].ConflictReason)
	}
	if !strings.Contains(tasks[0].ConflictReason, "queued") || !strings.Contains(tasks[0].ConflictReason, "result.json") {
		t.Errorf("t1 的原因要点名 status 与产物件（实得 %q）", tasks[0].ConflictReason)
	}
	if tasks[0].IssueStatus != "done" {
		t.Errorf("t1 的 issue_status 必须取台账（done），实得 %q", tasks[0].IssueStatus)
	}

	if tasks[1].StatusConflict {
		t.Errorf("t2 内存态与台账一致且有产物缺失，不该报矛盾（reason=%q）", tasks[1].ConflictReason)
	}
	if tasks[1].IssueStatus != "dead" {
		t.Errorf("t2 台账 failed 必须映射成 dead，实得 %q", tasks[1].IssueStatus)
	}

	if tasks[2].StatusConflict || tasks[2].ArtifactPresent {
		t.Errorf("t3 无台账无产物，不该报矛盾（conflict=%v artifact=%v）", tasks[2].StatusConflict, tasks[2].ArtifactPresent)
	}
}

// TestLedgerStatusReadsHistoryObject —— history 写成对象（map[id]*Task）而非数组时，
// ledgerStatusByID 仍能把每条 id→status 读出来（缺口：旧实现 raw[part].([]any) 漏掉对象形态）。
func TestLedgerStatusReadsHistoryObject(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", stateDir)

	// 台账：history 写成 map[id]{status} 对象（与 tasks_persist.go 的 History map[string]*Task 同形）。
	ledger := map[string]any{
		"queue":   []any{},
		"running": []any{},
		"waiting": []any{},
		"history": map[string]any{
			"a1": map[string]any{"status": "done"},
			"a2": map[string]any{"status": "failed"},
		},
	}
	raw, _ := json.Marshal(ledger)
	if err := os.WriteFile(filepath.Join(stateDir, "zerg-tasks.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	got := ledgerStatusByID()
	for id, want := range map[string]string{"a1": "done", "a2": "failed"} {
		if got[id] != want {
			t.Errorf("ledgerStatusByID(%q)=%q，want %q（history 对象必须逐条读出）", id, got[id], want)
		}
	}
}

// TestLedgerStatusNilWhenFileMissing —— 台账文件不存在 ⇒ ledgerStatusByID() 返回 nil（读不到 ⇒ nil，调用方照旧只出内存态）。
func TestLedgerStatusNilWhenFileMissing(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", stateDir)

	got := ledgerStatusByID()
	if got != nil {
		t.Errorf("台账文件不存在应返回 nil，实得 %q", got)
	}
}

// TestLedgerStatusReadsArrayParts —— queue 写成数组、history 写成对象，两种形态都能取到 status。
func TestLedgerStatusReadsArrayParts(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", stateDir)

	ledger := map[string]any{
		"queue": []any{
			map[string]any{"id": "q1", "status": "queued"},
			map[string]any{"id": "q2", "status": "queued"},
		},
		"running": []any{},
		"waiting": []any{},
		"history": map[string]any{
			"h1": map[string]any{"status": "done"},
			"h2": map[string]any{"status": "failed"},
		},
	}
	raw, _ := json.Marshal(ledger)
	if err := os.WriteFile(filepath.Join(stateDir, "zerg-tasks.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	got := ledgerStatusByID()
	for id, want := range map[string]string{"q1": "queued", "q2": "queued", "h1": "done", "h2": "failed"} {
		if got[id] != want {
			t.Errorf("ledgerStatusByID(%q)=%q，want %q", id, got[id], want)
		}
	}
}

// TestWorktreeObservationFields —— 工作树观测面：worktree_path 命中既有真源、worktree_exists 按盘上判定
func TestWorktreeObservationFields(t *testing.T) {
	stateDir := t.TempDir()
	taskRoot := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", stateDir)
	t.Setenv("ZERG_TASK_ROOT", taskRoot)

	// <repo>/../zerg-wt/<branch> 路径必须由 worktreePathFor 单真源给出
	repo := filepath.Join(taskRoot, "repo")
	branch := worktreeBranchFor("task-wt")
	wantPath := worktreePathFor(repo, branch)

	// 情况 1：树已建 → exists=true，且 path 走既有真源
	wt := filepath.Join(wantPath, "wt")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	tasks := []*Task{{ID: "task-wt", Type: "internal", Workdir: repo}}
	annotateTaskStateTruth(tasks)
	if tasks[0].WorktreePath != wantPath {
		t.Errorf("worktree_path 须命中既有真源（实得 %q，want %q）", tasks[0].WorktreePath, wantPath)
	}
	if !tasks[0].WorktreeExists {
		t.Errorf("worktree_path 指向目录存在 ⇒ exists=true，实得 %v", tasks[0].WorktreeExists)
	}

	// 情况 2：未建树 → path 命中真源、exists=false
	tasks2 := []*Task{{ID: "task-nt", Type: "internal", Workdir: repo}}
	annotateTaskStateTruth(tasks2)
	if tasks2[0].WorktreePath != worktreePathFor(repo, worktreeBranchFor("task-nt")) {
		t.Errorf("未建树时 path 仍须命中既有真源（实得 %q）", tasks2[0].WorktreePath)
	}
	if tasks2[0].WorktreeExists {
		t.Errorf("未建树 ⇒ exists=false，实得 %v", tasks2[0].WorktreeExists)
	}

	// 情况 3：外部任务 ⇒ 不建树、path 空、exists=false
	tasks3 := []*Task{{ID: "task-ext", Type: "external", Workdir: repo}}
	annotateTaskStateTruth(tasks3)
	if tasks3[0].WorktreePath != "" {
		t.Errorf("外部任务 worktree_path 须为空，实得 %q", tasks3[0].WorktreePath)
	}
	if tasks3[0].WorktreeExists {
		t.Errorf("外部任务 worktree_exists 须为 false，实得 %v", tasks3[0].WorktreeExists)
	}
}
