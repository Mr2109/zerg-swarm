package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 片间契约卡（治本 §15.2 第三层）：导出签名变了必须让下游看到，别让它按旧签名猜。
func TestContractDiffLines(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("checkout", "-q", "-b", "main")

	v1 := "package p\n\ntype T struct{}\n\nfunc Foo(a int) error { return nil }\n\nfunc Baz() {}\n"
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte(v1), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "-A")
	run("commit", "-q", "-m", "v1")
	// 真实场景：任务在自己的分支上改，main 保持不动 ⇒ merge-base = v1
	run("checkout", "-q", "-b", "task")

	// 改签名 + 新增导出 + 删一个导出
	v2 := "package p\n\ntype T struct{}\n\nfunc Foo(a string, n int) error { return nil }\n\nfunc Bar() int { return 1 }\n"
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte(v2), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "-A")
	run("commit", "-q", "-m", "v2")

	lines := contractDiffLines(dir)
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "~ Foo") {
		t.Fatalf("改签名应出 ~ 行，实得：\n%s", joined)
	}
	if !strings.Contains(joined, "+ Bar") {
		t.Fatalf("新增导出应出 + 行，实得：\n%s", joined)
	}
	if !strings.Contains(joined, "- Baz") {
		t.Fatalf("删除导出应出 - 行，实得：\n%s", joined)
	}
	if len(lines) > contractCardMaxLines+1 {
		t.Fatalf("超过行数上限：%d", len(lines))
	}
}
