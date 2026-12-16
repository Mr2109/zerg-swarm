// family_dev_diff_test.go —— `zerg work diff --file` 的**过滤**行为面（本单：传了 --file 仍列全量）。
//
// 钉住四格（题面验收）：
//
//	① 单件：`--file <一件>` ⇒ 只列那件；
//	② 多件：`--file A --file B` ⇒ 列 A+B（**不许**只认最后/第一枚）；
//	③ 不存在的件：逐件点名 + 退码 2（✗ 静默返回空 —— 那是「过滤了但看不出错」的假绿）；
//	④ 不给 `--file` ⇒ 行为不变（仍是全量 stat）。
//
// ★ 走**真解析器** `parseInvocation`：本 bug 的病灶正是「旗标进了 `inv.kv`、命令却去扫
// `inv.args`」—— 手工塞 `inv.args` 的测试会把这个病**测绿**（假阴性），所以这里必须按
// 生产同一条路解参数。
package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// wdfRepo 造一枚真 git 仓：`core/` 下三件已提交，然后三件都改一遍（全量 = 3 件）。
func wdfRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		full := append([]string{"-C", root, "-c", "user.email=t@example.com", "-c", "user.name=t"}, args...)
		if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
			t.Fatalf("夹具 git %v 失败：%v · %s", args, err, strings.TrimSpace(string(out)))
		}
	}
	for _, n := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(root, "core", n), []byte("v1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	git("add", ".")
	git("commit", "-q", "-m", "base")
	for _, n := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(root, "core", n), []byte("v1\nv2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// wdfRun 按**生产同一条路**解参数并跑 cmdDevDiff。
func wdfRun(t *testing.T, root string, args ...string) (int, string, string) {
	t.Helper()
	t.Setenv("ZERG_REPO", root)
	inv, err := parseInvocation(append([]string{"work", "diff"}, args...))
	if err != nil {
		t.Fatalf("parseInvocation(%v) 失败：%v", args, err)
	}
	var out, errb bytes.Buffer
	rc := cmdDevDiff(inv, &out, &errb)
	return rc, out.String(), errb.String()
}

// wdfListed —— stat 输出里出现的件名（末行是 `N files changed`，不算件）。
func wdfListed(stdout string) []string {
	var got []string
	for _, ln := range strings.Split(stdout, "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" || strings.Contains(ln, "file changed") || strings.Contains(ln, "files changed") {
			continue
		}
		if i := strings.Index(ln, "|"); i > 0 {
			got = append(got, strings.TrimSpace(ln[:i]))
		}
	}
	return got
}

// ① 单件过滤。
func TestWorkDiffSingleFileFilters(t *testing.T) {
	root := wdfRepo(t)
	rc, stdout, errb := wdfRun(t, root, "--file", "core/a.txt", "--stat")
	if rc != 0 {
		t.Fatalf("单件 ⇒ rc=0，得到 %d · stderr=%s", rc, errb)
	}
	got := wdfListed(stdout)
	if len(got) != 1 || got[0] != "core/a.txt" {
		t.Fatalf("`--file core/a.txt` 应只列这一件，实得 %v · stdout=%s", got, stdout)
	}
}

// ② 多件（`--file` 可重复）。
func TestWorkDiffMultiFileFilters(t *testing.T) {
	root := wdfRepo(t)
	rc, stdout, errb := wdfRun(t, root, "--file", "core/a.txt", "--file", "core/c.txt", "--stat")
	if rc != 0 {
		t.Fatalf("多件 ⇒ rc=0，得到 %d · stderr=%s", rc, errb)
	}
	got := wdfListed(stdout)
	if len(got) != 2 || got[0] != "core/a.txt" || got[1] != "core/c.txt" {
		t.Fatalf("`--file a --file c` 应只列两件，实得 %v · stdout=%s", got, stdout)
	}
}

// ③ 不存在的件：点名 + rc=2（不许静默空）。
func TestWorkDiffMissingFileUsageError(t *testing.T) {
	root := wdfRepo(t)
	rc, stdout, errb := wdfRun(t, root, "--file", "core/a.txt", "--file", "core/no-such-zz.txt", "--stat")
	if rc != 2 {
		t.Fatalf("不存在件 ⇒ 退码 2，得到 %d · stdout=%s · stderr=%s", rc, stdout, errb)
	}
	if stdout != "" {
		t.Fatalf("用法错不该给 diff 正文 · stdout=%s", stdout)
	}
	if !strings.Contains(errb, "core/no-such-zz.txt") {
		t.Fatalf("stderr 必须**点名**那枚不存在的件 · stderr=%s", errb)
	}
}

// ④ 不给 --file：行为不变（全量）。
func TestWorkDiffNoFileKeepsFullList(t *testing.T) {
	root := wdfRepo(t)
	rc, stdout, errb := wdfRun(t, root, "--stat")
	if rc != 0 {
		t.Fatalf("无 --file ⇒ rc=0，得到 %d · stderr=%s", rc, errb)
	}
	if got := wdfListed(stdout); len(got) != 3 {
		t.Fatalf("无 --file 应列全量 3 件，实得 %v · stdout=%s", got, stdout)
	}
}
