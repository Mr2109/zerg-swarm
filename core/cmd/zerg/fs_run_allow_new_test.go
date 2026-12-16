package main

import "testing"

// TestFsRunSubAllowedNewEntries —— 2026-11-21（Mr2109 拍）新增口径的两态。
//
// 放行：`du`（只读体积）· `git worktree list` · `git branch --list`。
// 仍拒：`git worktree add|remove|prune`（会建删树）· `git branch -D|-d|-m`（会改分支）。
func TestFsRunSubAllowedNewEntries(t *testing.T) {
	ok := [][]string{
		{"du", "-sh", "../zerg-wt"},
		{"du", "-s", "."},
		{"git", "worktree", "list"},
		{"git", "branch", "--list"},
		{"git", "branch", "-a"},
		{"du", "x"}, // du 只读 ⇒ 参数形状不构成风险（限制它反而做不成实验）
	}
	for _, argv := range ok {
		if got, why := fsRunSubAllowed(argv[0], argv[1:]); !got {
			t.Fatalf("%v 应放行，实得拒执：%s", argv, why)
		}
	}
	bad := [][]string{
		{"git", "worktree", "add", "x"},
		{"git", "worktree", "remove", "x"},
		{"git", "worktree", "prune"},
		{"git", "branch", "-D", "wt-x"},
		{"git", "branch", "-d", "wt-x"},
		{"git", "branch", "-m", "a", "b"},
	}
	for _, argv := range bad {
		if got, _ := fsRunSubAllowed(argv[0], argv[1:]); got {
			t.Fatalf("%v 应拒执，实得放行", argv)
		}
	}
}
