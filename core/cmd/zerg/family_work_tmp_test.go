package main_test

// family_work_tmp_test.go —— `zerg work tmp list|clean` 的四组行为面（缺口 `GAP-20261102-05`）。
//
// 四组（每组一条正控 + 一条负控，全走**真二进制**：退出码 / 删除副作用只有子进程量得准）：
//
//	① 缺省干跑零删除：`list` 只报、`clean` 只给计划 —— 件一件都不能少。
//	② `--yes` 真删：未被持有、未跟踪、够老的件删掉，且**逐件点名**（输出里有 `删 <路径>`）。
//	③ 被进程持有不删：用 `flock(LOCK_EX)` 扣住一件 ⇒ 跳过 + 件还在。
//	④ 已跟踪件不删：`git add` 过的 `*.tmp` ⇒ 跳过 + 件还在。
//
// 另加一组参数/扫不了的口径：非法 `--hours` / 互斥旗标 ⇒ 2；目录读不到 ⇒ 8（不给结论）。
// 纪律：全程只在 `t.TempDir()` 里造件；状态目录用 `ZERG_STATE_DIR` 指到临时目录 ⇒ 不碰真盘。

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// workTmpWriteOld —— 造一件「够老」的残留（mtime 拨到 N 小时前 ⇒ 不靠 sleep）。
func workTmpWriteOld(t *testing.T, path, body string, age time.Duration) {
	t.Helper()
	mustWrite(t, path, body)
	ts := time.Now().Add(-age)
	if err := os.Chtimes(path, ts, ts); err != nil {
		t.Fatalf("拨 mtime：%v", err)
	}
}

// workTmpStateDir —— 把状态目录指到临时空目录（不扫真 `~/.zerg`）；返回该目录。
func workTmpStateDir(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", d)
	return d
}

// ① 缺省干跑零删除 —— `list` 只报、`clean` 只给计划。
func TestWorkTmpListAndDryRunZeroDelete(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := gitRepo(t)
	workTmpStateDir(t)

	a := filepath.Join(root, ".tmp-crash")
	b := filepath.Join(root, "half.tmp")
	workTmpWriteOld(t, a, "half-written", 48*time.Hour)
	workTmpWriteOld(t, b, "x", 48*time.Hour)

	rc, out, errb := execCase(t, bin, root, "work", "tmp", "list")
	if rc != 0 {
		t.Fatalf("`work tmp list` 有残留也退 0，得到 %d · stderr=%s", rc, errb)
	}
	for _, want := range []string{a, b, "可删", "残留 2 件"} {
		if !strings.Contains(out, want) {
			t.Errorf("list 人面缺 %q：\n%s", want, out)
		}
	}
	if !strings.Contains(out, "未持有") {
		t.Errorf("list 必须给「是否被进程持有」一格：\n%s", out)
	}

	rc, out, errb = execCase(t, bin, root, "work", "tmp", "clean")
	if rc != 0 {
		t.Fatalf("`work tmp clean`（缺省干跑）退 0，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(out, "干跑") || !strings.Contains(out, "将删") {
		t.Errorf("缺省必须是干跑且逐件给「将删」：\n%s", out)
	}
	for _, p := range []string{a, b} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("干跑删了件 %s（零删除被破坏）：%v", p, err)
		}
	}

	// 负控：干净根 ⇒ 残留 0 件，仍退 0（无残留不是错）。
	cleanRoot := gitRepo(t)
	rc, out, errb = execCase(t, bin, cleanRoot, "work", "tmp", "list")
	if rc != 0 {
		t.Fatalf("无残留 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(out, "残留 0 件") {
		t.Errorf("无残留人面必须是「残留 0 件」：\n%s", out)
	}
}

// ② `--yes` 真删：够老 + 未跟踪 + 未持有 ⇒ 删掉，且逐件点名；不够老的不动。
func TestWorkTmpCleanYesRemovesUntracked(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := gitRepo(t)
	workTmpStateDir(t)

	oldA := filepath.Join(root, ".tmp-dead")
	oldB := filepath.Join(root, "leftover.tmp")
	young := filepath.Join(root, ".tmp-young")
	workTmpWriteOld(t, oldA, "half", 48*time.Hour)
	workTmpWriteOld(t, oldB, "half", 30*time.Hour)
	workTmpWriteOld(t, young, "fresh", 1*time.Hour)

	rc, out, errb := execCase(t, bin, root, "work", "tmp", "clean", "--yes")
	if rc != 0 {
		t.Fatalf("`clean --yes` 删成功退 0，得到 %d · stderr=%s", rc, errb)
	}
	for _, p := range []string{oldA, oldB} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("够老的未跟踪件 %s 应被删（stat err=%v）", p, err)
		}
		if !strings.Contains(out, "删  "+p) {
			t.Errorf("真删前必须逐件点名 `删 <路径>`（可审计）——缺 %s：\n%s", p, out)
		}
	}
	if _, err := os.Stat(young); err != nil {
		t.Fatalf("未到 24h 的件不许删：%v", err)
	}
	if !strings.Contains(out, "未到 24h") {
		t.Errorf("跳过原因要写明「未到 24h」：\n%s", out)
	}
	if !strings.Contains(out, "已删 2 件") {
		t.Errorf("合计行要报「已删 2 件」：\n%s", out)
	}
}

// ③ 被进程持有永不删 —— 子进程探锁（flock 被占 ∪ lsof 见打开者）。
func TestWorkTmpCleanSkipsHeld(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := gitRepo(t)
	workTmpStateDir(t)

	held := filepath.Join(root, ".tmp-held")
	workTmpWriteOld(t, held, "still-being-written", 48*time.Hour)

	f, err := os.OpenFile(held, os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("开被持有件：%v", err)
	}
	defer func() { _ = f.Close() }()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatalf("扣锁（模拟活进程）：%v", err)
	}
	defer func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }()

	rc, out, errb := execCase(t, bin, root, "work", "tmp", "clean", "--yes")
	if rc != 0 {
		t.Fatalf("有被持有件时其余照常退 0，得到 %d · stderr=%s", rc, errb)
	}
	if _, err := os.Stat(held); err != nil {
		t.Fatalf("被进程持有的件**永不删**，却被删了：%v", err)
	}
	if !strings.Contains(out, "被持有") {
		t.Errorf("跳过原因要点名「被持有」：\n%s", out)
	}
	rc, out, _ = execCase(t, bin, root, "work", "tmp", "list")
	if rc != 0 {
		t.Fatalf("list 退 0，得到 %d", rc)
	}
	if !strings.Contains(out, "存疑（被持有）") {
		t.Errorf("list 建议列要给「存疑（被持有）」：\n%s", out)
	}
}

// ④ 已跟踪件永不删 —— 即使名字叫 `*.tmp`（名字不是判据，`git ls-files` 才是）。
func TestWorkTmpCleanSkipsTracked(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := gitRepo(t)
	workTmpStateDir(t)

	tracked := filepath.Join(root, "keep.tmp")
	workTmpWriteOld(t, tracked, "tracked on purpose", 48*time.Hour)
	cmd := exec.Command("git", "-C", root, "add", "keep.tmp")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("`git add keep.tmp`：%v（%s）", err, out)
	}

	rc, out, errb := execCase(t, bin, root, "work", "tmp", "clean", "--yes")
	if rc != 0 {
		t.Fatalf("`clean --yes` 退 0，得到 %d · stderr=%s", rc, errb)
	}
	if _, err := os.Stat(tracked); err != nil {
		t.Fatalf("已跟踪件不许删（哪怕叫 *.tmp）：%v", err)
	}
	if !strings.Contains(out, "已跟踪") {
		t.Errorf("跳过原因要点名「已跟踪」：\n%s", out)
	}
}

// ⑤ 参数非法 ⇒ 2；扫不了 ⇒ 8（不给结论，一件不删）。
func TestWorkTmpArgsAndScanFail(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := gitRepo(t)
	workTmpStateDir(t)

	dead := filepath.Join(root, ".tmp-dead")
	workTmpWriteOld(t, dead, "half", 48*time.Hour)

	rc, _, errb := execCase(t, bin, root, "work", "tmp", "clean", "--hours", "abc", "--yes")
	if rc != 2 {
		t.Fatalf("`--hours abc` ⇒ 用法错 2，得到 %d · stderr=%s", rc, errb)
	}
	rc, _, errb = execCase(t, bin, root, "work", "tmp", "clean", "--dry-run", "--yes")
	if rc != 2 {
		t.Fatalf("`--dry-run --yes` 互斥 ⇒ 2，得到 %d · stderr=%s", rc, errb)
	}
	if _, err := os.Stat(dead); err != nil {
		t.Fatalf("用法错时零副作用（件不许少）：%v", err)
	}

	if os.Geteuid() == 0 {
		t.Skip("root 无视目录权限 ⇒ 造不出「扫不了」")
	}
	locked := filepath.Join(t.TempDir(), "locked")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	rc, out, errb := execCase(t, bin, root, "work", "tmp", "clean", "--root", locked, "--yes")
	if rc != 8 {
		t.Fatalf("根读不到 ⇒ 8（不给结论），得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(errb, "扫不了") {
		t.Errorf("扫不了要点名（stderr）：%s", errb)
	}
	if strings.Contains(out, "删  ") {
		t.Errorf("扫不全时一件都不许删：\n%s", out)
	}
	if _, err := os.Stat(dead); err != nil {
		t.Fatalf("扫不了时零副作用（件不许少）：%v", err)
	}
}
