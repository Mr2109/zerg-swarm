package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestCodeArtifactDegradeHasReason —— G17 判据：取不到 git 状态时仍放行（不误杀），
// 但**必须交出降级原因**（调用方据此记 Notes/标 Degraded），✗ 不许静默 return true。
func TestCodeArtifactDegradeHasReason(t *testing.T) {
	// 指向一个不是 git 仓的目录 ⇒ repoDirtySet 必失败
	dir := t.TempDir()
	old := repoRootForStep
	repoRootForStep = dir
	defer func() { repoRootForStep = old }()

	st := TaskStep{N: 1, Do: "改代码", OutputKind: "code"}
	ok, why := stepCodeArtifactOK(st, map[string]string{})
	if !ok {
		t.Fatal("取不到 git 状态应放行（宁可放行也不误杀）")
	}
	if strings.TrimSpace(why) == "" {
		t.Fatal("降级必须给原因 —— 否则仓不可读时所有步都「有产物」，谁也查不出")
	}
}

// TestDirtySetSeesIgnoredChange —— G18 判据：改到 .gitignore 忽略区里的文件也算产物。
//
// 病灶：产物判定走 `git status --porcelain`，被忽略的件改动**看不见**
// ⇒ 改到忽略目录里的步永远判「无改动」，永远完不成。
func TestDirtySetSeesIgnoredChange(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) (string, error) {
		c := exec.Command("git", args...)
		c.Dir = dir
		b, err := c.CombinedOutput()
		return string(b), err
	}
	if _, err := run("init", "-q", "-b", "main"); err != nil {
		t.Skipf("git 不可用：%v", err)
	}
	_, _ = run("config", "user.email", "t@t")
	_, _ = run("config", "user.name", "t")
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("out/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "-A")
	if out, err := run("commit", "-q", "-m", "init"); err != nil {
		t.Fatalf("初始提交失败：%v %s", err, out)
	}
	if err := os.MkdirAll(filepath.Join(dir, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	ignored := filepath.Join(dir, "out", "log.txt")
	if err := os.WriteFile(ignored, []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := repoDirtySet(dir)
	if err != nil {
		t.Fatalf("repoDirtySet: %v", err)
	}
	if _, ok := before["out/log.txt"]; !ok {
		t.Fatalf("忽略区文件应进快照，实得快照键：%v", dirtyKeysOf(before))
	}
	// 改内容（忽略区，git status 不会显示）⇒ 快照值必须变
	if err := os.WriteFile(ignored, []byte("bbbbbbbb"), 0o644); err != nil {
		t.Fatal(err)
	}
	after, err := repoDirtySet(dir)
	if err != nil {
		t.Fatalf("repoDirtySet: %v", err)
	}
	if before["out/log.txt"] == after["out/log.txt"] {
		t.Fatal("改了忽略区文件而快照值没变 ⇒ G18 未修（该步会被判「无改动」）")
	}
}

func dirtyKeysOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
