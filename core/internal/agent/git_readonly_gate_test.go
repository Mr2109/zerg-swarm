package agent

// git_readonly_gate_test.go —— 只读 git 闸的两侧判据（2026-12-12 · B2）。
//
// 正控：真只读形态必须放行（lane 的日常取证就靠这些）。
// 必拒：每条拒法都要有一条用例 —— 只加正控等于把闸放宽了。

import "testing"

func TestGitReadOnlyCommand(t *testing.T) {
	allow := []string{
		"git status",
		"git status --porcelain",
		"git -C /Users/ms01/zerg-wt/chat-1 status --short",
		"git log --oneline -20",
		"git log --grep=itask -n 5",
		"git diff --stat",
		"git diff HEAD~1 -- core/cmd/zerg/family_chat.go",
		"git show 3661cbead --stat",
		"git blame core/cmd/zerg/family_chat.go",
		"git rev-parse HEAD",
		"git ls-files core/cmd/zerg",
		"git branch",
		"git branch -a",
		"git branch --show-current",
		"git tag",
		"git remote -v",
		"git worktree list",
		"git stash list",
		"git config --get user.name",
		"git reflog",
	}
	for _, c := range allow {
		if !gitReadOnlyCommand(c) {
			t.Fatalf("应放行却被拒：%q", c)
		}
	}

	deny := []string{
		"",                            // 空串
		"ls",                          // 不是 git
		"git",                         // 只有 git
		"git push",                    // 写远端
		"git commit -m x",             // 写仓
		"git add .",                   // 写索引
		"git checkout main",           // 动工作树
		"git reset --hard",            // 动历史
		"git gc",                      // 不在闭集
		"git filter-branch",           // 不在闭集
		"git status; rm -rf ~/00Zerg", // 元字符
		"git status | cat",            // 管道
		"git log > /tmp/x",            // 重定向
		"git log $(whoami)",           // 命令替换
		"git status `id`",             // 反引号
		"git branch -d main",          // 删分支
		"git branch -D feat",          // 强删分支
		"git tag -a v1 -m x",          // 建附注标签
		"git tag -d v1",               // 删标签
		"git stash drop",              // 丢 stash
		"git stash pop",               // 动工作树
		"git remote add origin x",     // 改远端
		"git config user.name x",      // 写配置（无 --get）
		"git config --global a b",     // 写全局配置
		"git worktree add /tmp/x",     // 建树
		"git worktree remove /tmp/x",  // 删树
		"git diff --output=/tmp/p",    // 落盘
		"git show --output /tmp/p",    // 落盘
		"git submodule update --init",
		"git branch feat-x", // 位置参数 = 创建分支
		"git tag v1.0",      // 位置参数 = 创建轻量标签
		"git branch -c a b", // 复制分支
		"git worktree list --porcelain; rm -rf /tmp/x",
		"git reflog expire --all",
		"git -C /tmp push", // -C 只是定位树，不改判子命令
		"git -C /tmp add .",
	}

	for _, c := range deny {
		if gitReadOnlyCommand(c) {
			t.Fatalf("应拒却放行：%q", c)
		}
	}
}
