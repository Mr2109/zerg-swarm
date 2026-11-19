package api

import (
	"context"
	"strings"
	"testing"
)

// TestTaskLaneRejectsDestructiveGit —— 任务车道禁改 git 状态（实测 mirror 任务自跑 git stash 自毁）。
func TestTaskLaneRejectsDestructiveGit(t *testing.T) {
	cases := []string{
		"git stash",
		"git stash push -m x",
		"cd core && git checkout -- .",
		"git reset --hard HEAD",
		"git clean -fd",
		"git switch main",
	}
	for _, c := range cases {
		_, _, err := taskKernelToolExec(context.Background(), "bash", map[string]any{"command": c})
		if err == nil {
			t.Errorf("应拒绝：%q", c)
		} else if !strings.Contains(err.Error(), "禁止改 git 状态") {
			t.Errorf("拒执法要说清原因：%v", err)
		}
	}
	// 只读的 git 查询不该被拦（走到通用执行口后可能因环境失败，但不该被本闸拒绝）
	for _, c := range []string{"git status", "git diff --stat", "git log -1"} {
		_, _, err := taskKernelToolExec(context.Background(), "bash", map[string]any{"command": c})
		if err != nil && strings.Contains(err.Error(), "禁止改 git 状态") {
			t.Errorf("只读 git 不该被本闸拦：%q → %v", c, err)
		}
	}
}
