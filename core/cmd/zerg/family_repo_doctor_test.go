package main_test

// family_repo_doctor_test.go —— `zerg repo doctor`（缺口 `GAP-20261102-06`）的三条硬判据。
//
// ① 干净仓 ⇒ 五格齐 + 结论「干净」+ rc=0，且**跑前跑后工作树/HEAD 逐字不变**（只读实证）；
// ② 造一个未跟踪大件 + 三类遗留物 ⇒ 未跟踪件数 / 总字节 / 最大件 / 遗留物计数都对得上；
// ③ 非 git 目录 ⇒ rc=2（并说明「不是 git 仓」），不编造「干净」。
//
// 一律走**从源码构建**的二进制（`zergBinaryFromSource`）：`bin/zerg` 是上一版构建产物，
// 本命令还没进那一枚；拿 `bin/zerg` 跑会得到「未知子命令 2」而不是被测行为（假绿）。

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// repoDoctorGitOut —— 在 root 里跑一条只读 git，返回 stdout（判「跑前跑后有没有被改」用）。
func repoDoctorGitOut(t *testing.T, root string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root, "--no-optional-locks"}, args...)...)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v：%v", args, err)
	}
	return string(out)
}

// TestRepoDoctor_CleanRepoFiveCells —— ① 干净仓：五格齐 + 结论「干净」+ rc=0 + 零写面。
func TestRepoDoctor_CleanRepoFiveCells(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := gitRepo(t)

	before := repoDoctorGitOut(t, root, "status", "--porcelain=v1", "-uall")
	beforeHead := repoDoctorGitOut(t, root, "rev-parse", "HEAD")

	rc, out, errb := execCase(t, bin, root, "repo", "doctor")
	if rc != 0 {
		t.Fatalf("干净仓 ⇒ 退 0（脏不是错，干净更不是），得到 %d · stderr=%s", rc, errb)
	}
	for _, want := range []string{"1) 分支 ", "2) 未跟踪 0 件", "3) 远端 ", "4) 遗留物：", "5) 结论：" + repoDoctorCleanWord} {
		if !strings.Contains(out, want) {
			t.Errorf("五格缺一格 %q：out=%q", want, out)
		}
	}
	if !strings.Contains(out, "只读") {
		t.Errorf("人面没写明「只读」：%q", out)
	}
	if got := repoDoctorGitOut(t, root, "status", "--porcelain=v1", "-uall"); got != before {
		t.Errorf("体检改了工作树：跑前 %q · 跑后 %q", before, got)
	}
	if got := repoDoctorGitOut(t, root, "rev-parse", "HEAD"); got != beforeHead {
		t.Errorf("体检动了 HEAD：跑前 %q · 跑后 %q", beforeHead, got)
	}
}

// TestRepoDoctor_UntrackedBytesAndTop3 —— ② 未跟踪大件 + 遗留物：计数/字节/top3/遗留物逐格对得上。
func TestRepoDoctor_UntrackedBytesAndTop3(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := gitRepo(t)

	// 三件未跟踪：大 / 中 / 小（大件放最后造，确保 top3 排序不是文件系统序）。
	mustWrite(t, filepath.Join(root, "notes.txt"), "hi\n") // 3 B
	mustWrite(t, filepath.Join(root, "mid.bin"), strings.Repeat("m", 2048))
	big := bytes.Repeat([]byte("B"), 3*1024*1024) // 3 MiB
	if err := os.WriteFile(filepath.Join(root, "big.bin"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	// 遗留物：四类各 1 件（`.tmp-*` 是隐藏件，porcelain 不会把它当未跟踪的重叠件）。
	mustWrite(t, filepath.Join(root, "a.go.orig"), "x")
	mustWrite(t, filepath.Join(root, "b.go.rej"), "x")
	mustWrite(t, filepath.Join(root, ".tmp-leftover"), "x")
	mustWrite(t, filepath.Join(root, "c.go.bak"), "x")

	rc, out, errb := execCase(t, bin, root, "repo", "doctor")
	if rc != 0 {
		t.Fatalf("有未跟踪件/遗留物 ⇒ 退 0（脏不是错），得到 %d · stderr=%s", rc, errb)
	}

	// 未跟踪 7 件 = notes.txt + mid.bin + big.bin + .tmp-leftover + 三类遗留物（`*.orig`/`*.rej`/`*.bak`）。
	const wantBytes = int64(3 + 2048 + 3*1024*1024 + 4) // 末 4 = .tmp-leftover/`*.orig`/`*.rej`/`*.bak` 各 1 字节
	if !strings.Contains(out, "未跟踪 7 件") {
		t.Errorf("未跟踪件数对不上（应 7）：%q", out)
	}
	if !strings.Contains(out, "共 "+strconv.FormatInt(wantBytes, 10)+" 字节") {
		t.Errorf("未跟踪总字节对不上（应 %d）：%q", wantBytes, out)
	}
	// top3：big.bin 必须排第一（同大小按路径定序，这里大小唯一）。
	idx := strings.Index(out, "｜最大 3：")
	if idx < 0 {
		t.Fatalf("第二格没报 top3：%q", out)
	}
	top := out[idx:]
	if !strings.HasPrefix(top, "｜最大 3：big.bin（") {
		t.Errorf("top3 第一件不是最大的 big.bin：%q", out)
	}
	for _, name := range []string{"big.bin", "mid.bin", "notes.txt"} {
		if !strings.Contains(top, name) {
			t.Errorf("top3 漏了 %s：%q", name, out)
		}
	}
	if strings.Contains(top, ".tmp-leftover") {
		t.Errorf("top3 只该有最大的 3 件，出现了第 4 件：%q", out)
	}
	// 遗留物四类各 1 件 ⇒ 共 4 件。
	if !strings.Contains(out, "*.orig 1") || !strings.Contains(out, "*.rej 1") ||
		!strings.Contains(out, ".tmp-* 1") || !strings.Contains(out, "*.bak 1") ||
		!strings.Contains(out, "（共 4 件") {
		t.Errorf("遗留物计数对不上（应四类各 1、共 4）：%q", out)
	}
	if !strings.Contains(out, "结论：脏 7 件 · 有遗留物 4 件") {
		t.Errorf("结论行对不上（应「脏 7 件 · 有遗留物 4 件」）：%q", out)
	}
}

// TestRepoDoctor_NotAGitRepoExit2 —— ③ 非 git 目录 ⇒ rc=2（并说明），不装绿。
func TestRepoDoctor_NotAGitRepoExit2(t *testing.T) {
	bin := zergBinaryFromSource(t)
	plain := t.TempDir()
	mustWrite(t, filepath.Join(plain, "readme.txt"), "not a repo\n")

	rc, out, errb := execCase(t, bin, plain, "repo", "doctor")
	if rc != 2 {
		t.Fatalf("非 git 目录 ⇒ 退 2，得到 %d（out=%q err=%q）", rc, out, errb)
	}
	if !strings.Contains(errb, "不是 git 仓") {
		t.Errorf("退 2 没说明「不是 git 仓」：stderr=%q", errb)
	}
	if strings.Contains(out, "结论：") {
		t.Errorf("退 2 时不许给结论：out=%q", out)
	}

	// 写旗标 ⇒ 也退 2（只读牙）；`--commit` / `--add` / `--reset` 既是**别族真旗标**（解析器会静默收下），
	// 又在 `repoWriteWords` 闭集里 —— 正是这道牙要拦的那一格（`--fetch` 反而会先被未知旗标挡掉）。
	root := gitRepo(t)
	rc, _, errb = execCase(t, bin, root, "repo", "doctor", "--commit")
	if rc != 2 {
		t.Errorf("写旗标 `--commit` ⇒ 退 2，得到 %d（err=%q）", rc, errb)
	}
	if !strings.Contains(errb, "只读") {
		t.Errorf("写旗标拒执没写明「只读」：%q", errb)
	}
}

// TestRepoDoctor_AheadBehindWithoutFetch —— ③ 领先/落后：只读 `rev-list` 现读，跑完 remote-ref 一个字节不动。
func TestRepoDoctor_AheadBehindWithoutFetch(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := gitRepo(t)
	bare := filepath.Join(t.TempDir(), "remote.git")
	for _, argv := range [][]string{
		{"init", "-q", "--bare", "-b", "main", bare},
		{"-C", root, "remote", "add", "origin", bare},
		{"-C", root, "push", "-q", "-u", "origin", "main"},
	} {
		if out, err := exec.Command("git", argv...).CombinedOutput(); err != nil {
			t.Fatalf("建上游 `git %v`：%v（%s）", argv, err, out)
		}
	}
	// 本地领先 2 笔。
	for i := 0; i < 2; i++ {
		mustWrite(t, filepath.Join(root, "local.txt"), strings.Repeat("l", i+1))
		if out, err := exec.Command("git", "-C", root, "add", "-A").CombinedOutput(); err != nil {
			t.Fatalf("add：%v（%s）", err, out)
		}
		if out, err := exec.Command("git", "-C", root, "-c", "user.email=a@b", "-c", "user.name=a",
			"commit", "-q", "-m", "local").CombinedOutput(); err != nil {
			t.Fatalf("造本地提交：%v（%s）", err, out)
		}
	}
	// 另起一棵树推 1 笔到远端，再在**体检之外** fetch 一次（让本地 remote-ref 知道落后 1）。
	other := filepath.Join(t.TempDir(), "other")
	if out, err := exec.Command("git", "clone", "-q", bare, other).CombinedOutput(); err != nil {
		t.Fatalf("clone：%v（%s）", err, out)
	}
	mustWrite(t, filepath.Join(other, "remote.txt"), "r\n")
	for _, argv := range [][]string{
		{"-C", other, "add", "-A"},
		{"-C", other, "-c", "user.email=a@b", "-c", "user.name=a", "commit", "-q", "-m", "remote"},
		{"-C", other, "push", "-q", "origin", "main"},
		{"-C", root, "fetch", "-q", "origin"},
	} {
		if out, err := exec.Command("git", argv...).CombinedOutput(); err != nil {
			t.Fatalf("`git %v`：%v（%s）", argv, err, out)
		}
	}

	before := repoDoctorGitOut(t, root, "rev-parse", "origin/main")
	rc, out, errb := execCase(t, bin, root, "repo", "doctor")
	if rc != 0 {
		t.Fatalf("有上游 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(out, "远端 origin/main · 领先 2 / 落后 1") {
		t.Errorf("领先/落后对不上（应 origin/main · 领先 2 / 落后 1）：%q", out)
	}
	if got := repoDoctorGitOut(t, root, "rev-parse", "origin/main"); got != before {
		t.Errorf("体检动了远端引用（像偷偷 fetch 了）：跑前 %q · 跑后 %q", before, got)
	}
	// `--json` 同一格：数字原样带得出去（不是「判不了」）。
	_, js, _ := execCase(t, bin, root, "repo", "doctor", "--json", "upstream,ahead,behind")
	for _, want := range []string{`"upstream":"origin/main"`, `"ahead":"2"`, `"behind":"1"`} {
		if !strings.Contains(js, want) {
			t.Errorf("--json 缺 %s：%q", want, js)
		}
	}
}

// repoDoctorCleanWord —— 与实现侧 `repoDoctorVerdictClean` 同字面（测试侧只读一份，不影响实现）。
const repoDoctorCleanWord = "干净"
