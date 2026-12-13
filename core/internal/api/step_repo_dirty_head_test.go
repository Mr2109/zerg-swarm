package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// gitIn —— 在 dir 里跑 git（测试用）。
func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// 2026-12-13 事故回归：步末系统自己提交 ⇒ 工作树变干净 ⇒ 只看脏集就判「无产物」。
// 真任务 6/7（dispatch_probe.go +22/−1、rate_limit.go +10/−4）就是这么被判死的。
func TestStepCodeArtifactOKHeadCountsCommit(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "init")

	st := TaskStep{N: 1, Do: "改 core 里的代码", OutputKind: "code"}
	headBefore := repoHead(dir)
	before, err := repoDirtySet(dir)
	if err != nil {
		t.Fatal(err)
	}

	// 模型改文件 → 系统提交（step_loop 步末就是这样）⇒ 工作树又干净
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "step1")

	ok, why := stepCodeArtifactOKHead(st, before, headBefore, dir)
	if !ok {
		t.Fatalf("有提交却判无产物（why=%q）—— 这正是真任务 6/7 的死因", why)
	}

	// 负控：什么都没做 ⇒ 必须判无产物（否则「只写正文」的改码步会被放空）
	ok2, _ := stepCodeArtifactOKHead(st, before, repoHead(dir), dir)
	if ok2 {
		t.Fatal("零改动却判有产物 —— 会放过只写正文的假完成")
	}

	// 负控②：没给 headBefore（老调用面）且树干净 ⇒ 仍判无产物（保持旧语义，不偷偷放行）
	if ok3, _ := stepCodeArtifactOKHead(st, before, "", dir); ok3 {
		t.Fatal("无 HEAD 基线且树干净却判有产物")
	}
}
