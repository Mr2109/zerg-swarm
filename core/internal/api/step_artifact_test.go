package api

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// gitInitArtifactsFixture —— 隔离仓根：HOME 落临时目录，git init 后提交一个 tracked 件 code.txt
// （产物 step-N.md 刻意不建，保证 sha==""，让代落盘分支可被命中）。
// 返回 repoRoot（repoRootForStep 注入值）；改码步用例通过改 code.txt 复现「仓库有新增/变更」。
func gitInitArtifactsFixture(t *testing.T, taskID string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZERG_STEP_DRIVEN", "on")

	root := filepath.Join(home, ".zerg", "state", "zerg-tasks")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("mkdir worktree root: %v", err)
	}

	git(t, root, "init", "-q")
	git(t, root, "config", "user.email", "test@zerg")
	git(t, root, "config", "user.name", "zerg-test")

	// 一个非产物的 tracked 件：改码步用例「改这份文件」即改它（复现仓库有新增/变更）。
	codePath := filepath.Join(root, taskID, "code.txt")
	if err := os.MkdirAll(filepath.Dir(codePath), 0o755); err != nil {
		t.Fatalf("mkdir code dir: %v", err)
	}
	if err := os.WriteFile(codePath, []byte("// baseline code\n"), 0o644); err != nil {
		t.Fatalf("write code baseline: %v", err)
	}
	git(t, root, "add", codePath)
	git(t, root, "commit", "-q", "-m", "baseline")

	return root
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// TestCodeStepBodyOnlyNotDone —— 改码步只写正文、不改文件 ⇒ 仓库无新增/变更 ⇒ 代落盘不写 md、判无产物、不 done。
func TestCodeStepBodyOnlyNotDone(t *testing.T) {
	repo := gitInitArtifactsFixture(t, "task-body-only")
	repoRootForStep = repo
	t.Cleanup(func() { repoRootForStep = "" })

	s := &MasterScheduler{}
	task := &Task{ID: "task-body-only", Description: "改一处功能代码", Steps: []TaskStep{
		{N: 1, Kind: "do", Do: "改一处功能代码", Check: "test 1 -eq 1"},
	}}

	_, _, _, _, _ = s.runTaskSteps(context.Background(), task,
		func(_ context.Context, _, _, _ string) (string, bool, string, bool, error) {
			return "natural", true, "本轮写了一处正文但不落盘文件", false, nil
		})

	st := task.Steps[0]
	if st.Done {
		t.Errorf("改码步只写正文不改文件 ⇒ 不应 done，got done=true")
	}
	if _, err := os.Stat(stepArtifactPath("task-body-only", 1)); !os.IsNotExist(err) {
		t.Errorf("代落盘不应写 md（仓库无改动）：stat err=%v", err)
	}
}

// TestCodeStepRequiresDiff —— 改码步改了那份 tracked 件 ⇒ 仓库有变更 ⇒ 代落盘写 md、判有产物、done。
func TestCodeStepRequiresDiff(t *testing.T) {
	repo := gitInitArtifactsFixture(t, "task-requires-diff")
	repoRootForStep = repo
	t.Cleanup(func() { repoRootForStep = "" })

	s := &MasterScheduler{}
	task := &Task{ID: "task-requires-diff", Description: "改一处功能代码", Steps: []TaskStep{
		{N: 1, Kind: "do", Do: "改一处功能代码", Check: "test 1 -eq 1"},
	}}

	_, _, _, _, _ = s.runTaskSteps(context.Background(), task,
		func(_ context.Context, _, _, _ string) (string, bool, string, bool, error) {
			// 改那份 tracked 件（code.txt），模拟「改码步确实在仓库里动了东西」。
			_ = os.WriteFile(stepArtifactPath("task-requires-diff", 1), []byte("// modified code\n"), 0o644)
			return "natural", true, "改了一处 tracked 文件并写正文", false, nil
		})

	st := task.Steps[0]
	if !st.Done || st.Degraded {
		t.Errorf("改码步有仓库改动 ⇒ 应 done 且非 degraded，got done=%v degraded=%v", st.Done, st.Degraded)
	}
	if _, err := os.Stat(stepArtifactPath("task-requires-diff", 1)); err != nil {
		t.Errorf("代落盘应写 md（仓库有改动）：stat err=%v", err)
	}
}

// TestStepArtifactTypingRegression —— 文档步（do 含「文档」）仍可代落盘 step-N.md，即使仓库无改动。
func TestStepArtifactTypingRegression(t *testing.T) {
	repo := gitInitArtifactsFixture(t, "task-doc-typing")
	repoRootForStep = repo
	t.Cleanup(func() { repoRootForStep = "" })

	s := &MasterScheduler{}
	task := &Task{ID: "task-doc-typing", Description: "文档步", Steps: []TaskStep{
		{N: 1, Kind: "doc", Do: "写文档", Check: "test 1 -eq 1"},
	}}

	_, _, _, _, _ = s.runTaskSteps(context.Background(), task,
		func(_ context.Context, _, _, _ string) (string, bool, string, bool, error) {
			return "natural", true, "文档正文内容", false, nil
		})

	st := task.Steps[0]
	if !st.Done {
		t.Errorf("文档步应 done，got done=%v", st.Done)
	}
	if _, err := os.Stat(stepArtifactPath("task-doc-typing", 1)); err != nil {
		t.Errorf("文档步代落盘应写 step-N.md：stat err=%v", err)
	}
}

// TestReviewStepNoArtifactStillFails —— 声明为 code 的「核对」步，没有仓库改动 ⇒ 不 done。
// 防的是「把核对/验收/审查一律当文档步」的放宽被滥用：性质要看声明，不看词。
func TestReviewStepNoArtifactStillFails(t *testing.T) {
	repo := gitInitArtifactsFixture(t, "task-review-no-diff")
	repoRootForStep = repo
	t.Cleanup(func() { repoRootForStep = "" })

	s := &MasterScheduler{}
	task := &Task{ID: "task-review-no-diff", Description: "核对", Steps: []TaskStep{
		{N: 1, Kind: "do", Do: "按验收判据逐条核对", OutputKind: "code", Check: "test 1 -eq 1"},
	}}
	_, _, _, _, _ = s.runTaskSteps(context.Background(), task,
		func(_ context.Context, _, _, _ string) (string, bool, string, bool, error) {
			return "natural", true, "只写了核对结论，没改仓库", false, nil
		})
	if task.Steps[0].Done {
		t.Fatalf("声明 code 的核对步无 diff 不该 done")
	}
}

// TestExplicitDocStepSkipsDiff —— 声明 doc 的步不要求仓库改动（性质来自任务书，不靠 do 词）。
func TestExplicitDocStepSkipsDiff(t *testing.T) {
	repo := gitInitArtifactsFixture(t, "task-doc-declared")
	repoRootForStep = repo
	t.Cleanup(func() { repoRootForStep = "" })

	s := &MasterScheduler{}
	task := &Task{ID: "task-doc-declared", Description: "写说明", Steps: []TaskStep{
		{N: 1, Kind: "do", Do: "整理结论", OutputKind: "doc", Check: "test 1 -eq 1"},
	}}
	_, _, _, _, _ = s.runTaskSteps(context.Background(), task,
		func(_ context.Context, _, _, _ string) (string, bool, string, bool, error) {
			return "natural", true, "结论正文", false, nil
		})
	st := task.Steps[0]
	if !st.Done || st.Degraded {
		t.Fatalf("声明 doc 的步应 done 且非 degraded，got done=%v deg=%v", st.Done, st.Degraded)
	}
	if _, err := os.Stat(stepArtifactPath("task-doc-declared", 1)); err != nil {
		t.Fatalf("doc 步应代落盘 step-1.md：%v", err)
	}
}
