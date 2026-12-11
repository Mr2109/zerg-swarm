package api

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRunTaskStepsWorktreeRequired(t *testing.T) {
	orig := stepRequireWorktree
	t.Cleanup(func() { stepRequireWorktree = orig })

	// 断言 1：关开关 ⇒ 不报该错（fake run 被调用，返回 natural）
	stepRequireWorktree = false
	var callCount int
	// 签名与 runTaskSteps 的 run 形参逐字一致：func(ctx, sid, model, prompt string)
	fakeRun := func(_ context.Context, _, _, _ string) (string, bool, string, bool, error) {
		callCount++
		return "natural", true, "", false, nil
	}

	s := stepLoopFixture(t)
	task := &Task{
		ID:          "test-off",
		Description: "off-switch",
		// 只读步：不要求仓库改动（改码步在无 diff 时必然 partial，测点会跑偏）
		Steps:        []TaskStep{{N: 1, Kind: "check", Do: "只读核对", Check: "test 1 -eq 1"}},
		WorktreePath: "",
	}

	kind, _, _, _, err := s.runTaskSteps(context.Background(), task, fakeRun)
	if err != nil {
		t.Fatalf("断言1: 关开关时不应报错，got err=%v", err)
	}
	if kind != "natural" {
		t.Fatalf("断言1: 关开关时 kind 应为 natural，got %q", kind)
	}
	if callCount != 1 {
		t.Fatalf("断言1: fake run 应被调用 1 次，got %d", callCount)
	}

	// 断言 2：开开关 + WorktreePath="" ⇒ kind=="failed"、err 非空、run 未被调用
	// 造「建树必然失败」：把工作树根指到一个**普通文件**上 ⇒ MkdirAll 失败 ⇒ EnsureTaskWorktree 报错。
	notADir := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(notADir, []byte("x"), 0o644); err != nil {
		t.Fatalf("造不可建根失败：%v", err)
	}
	oldRoot := taskWorktreeRootOverride
	taskWorktreeRootOverride = notADir
	t.Cleanup(func() { taskWorktreeRootOverride = oldRoot })

	stepRequireWorktree = true
	callCount = 0
	fakeRun2 := func(_ context.Context, _, _, _ string) (string, bool, string, bool, error) {
		callCount++
		return "natural", true, "", false, nil
	}

	task2 := &Task{
		ID:           "test-on",
		Description:  "on-switch",
		Steps:        []TaskStep{{N: 1, Kind: "check", Do: "只读核对", Check: "test 1 -eq 1"}},
		WorktreePath: "",
	}

	kind2, _, _, _, err2 := s.runTaskSteps(context.Background(), task2, fakeRun2)
	if kind2 != "failed" {
		t.Fatalf("断言2: kind 应为 failed，got %q", kind2)
	}
	if err2 == nil {
		t.Fatal("断言2: err 应非空")
	}
	if callCount != 0 {
		t.Fatalf("断言2: fake run 不应被调用，got %d", callCount)
	}
}
