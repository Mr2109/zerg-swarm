package api

import (
	"path/filepath"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// TestMiscHelpersTaskEventFile 钉住 taskEventFile() 的路径派生：
// 文件名固定为 task-events.jsonl，目录即 statepath.Dir()。
func TestMiscHelpersTaskEventFile(t *testing.T) {
	got := taskEventFile()

	if base := filepath.Base(got); base != "task-events.jsonl" {
		t.Fatalf("taskEventFile() 文件名 = %q, 期望 %q", base, "task-events.jsonl")
	}
	if dir := filepath.Dir(got); dir != statepath.Dir() {
		t.Fatalf("taskEventFile() 目录 = %q, 期望 statepath.Dir() = %q", dir, statepath.Dir())
	}
}

// TestMiscHelpersItoa64 钉住 itoa64() 的十进制转换：零、正数、负数。
func TestMiscHelpersItoa64(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{0, "0"},
		{12345, "12345"},
		{-42, "-42"},
	}
	for _, c := range cases {
		if got := itoa64(c.in); got != c.want {
			t.Fatalf("itoa64(%d) = %q, 期望 %q", c.in, got, c.want)
		}
	}
}

// TestMiscHelpersStepRepoRootForSession 钉住 stepRepoRootForSession() 的两条分支：
// stepRequireWorktree=false ⇒ 直接 stepRepoRoot()；
// stepRequireWorktree=true 且会话未注册工作树 ⇒ 回落 stepRepoRoot()。
func TestMiscHelpersStepRepoRootForSession(t *testing.T) {
	orig := stepRequireWorktree
	t.Cleanup(func() { stepRequireWorktree = orig })

	// 分支一：不认会话树，直接回落。
	stepRequireWorktree = false
	if got := stepRepoRootForSession("misc-helpers-session"); got != stepRepoRoot() {
		t.Fatalf("stepRequireWorktree=false 时 stepRepoRootForSession() = %q, 期望 stepRepoRoot() = %q",
			got, stepRepoRoot())
	}

	// 分支二：认会话树，但本用例不注册工作树 ⇒ 会话树为空 ⇒ 回落。
	stepRequireWorktree = true
	if wt := GetChatSessionWorkdir("misc-helpers-session"); wt != "" {
		t.Fatalf("前置条件不成立：会话 misc-helpers-session 已有工作树 %q", wt)
	}
	if got := stepRepoRootForSession("misc-helpers-session"); got != stepRepoRoot() {
		t.Fatalf("stepRequireWorktree=true 且会话树为空时 stepRepoRootForSession() = %q, 期望 stepRepoRoot() = %q",
			got, stepRepoRoot())
	}
}
