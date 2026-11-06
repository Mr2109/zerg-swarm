// family_fs_write_at_test.go —— T26：`fs write --replace --at <件:行>`（定点行）。
//
// 病灶（对话面实测 · 任务 2542070000）：`--replace` 的每格 `old` 必须**恰好命中 1 次**，
// 命中多处直接 rc=2；两处**逐字相同**的行，`old` 加多长都是两处都中 ⇒ 命令面**无解**，
// 用户只能先 `code find` 自己确认唯一命中。`--at` 就是「点那一行」的入口。
//
// 成对负控（每一格都有相反的那一格）：
//
//	① 两处相同行 ＋ `--at 件:4` ⇒ rc=0 · **只改第 4 行**（第 2 行逐字不变 · 差异行数 1）；
//	② `--at` 行内容与 `old` 不符 / 行号越界 / 件名不符 ⇒ rc=2 **逐格点名**（✗ 猜着改）；
//	③ 不给 `--at` 两处命中 ⇒ rc=2 且判词报「命中 2 处，行号：2,4」＋ `--at` 指路；
//	④ 单处命中 ＋ `--at` ⇒ 正常改（`--at` 不改变「一处也照改」这一档）。
//
// 夹具全在 `t.TempDir()` 里（`ZERG_REPO` 指合成仓根 ⇒ 一个字节都不落真仓）。
package main_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fswaFixture —— 两处**逐字相同**的行：返回 (仓根, 仓内相对路径, 原文)。
func fswaFixture(t *testing.T) (string, string, string) {
	t.Helper()
	repo := t.TempDir()
	if r, err := filepath.EvalSymlinks(repo); err == nil {
		repo = r // macOS `/tmp -> /private/tmp`：父目录判据要真路径（同 fsuoReplaceFixture）
	}
	rel := filepath.Join("项目文档", "重复行.md")
	orig := "第一行：抬头\nDUP=1\n第三行：中间\nDUP=1\n第五行：收尾\n"
	mustWrite(t, filepath.Join(repo, rel), orig)
	return repo, rel, orig
}

func TestFSWrite_ReplaceAt_PointsOneLine(t *testing.T) {
	repo, rel, orig := fswaFixture(t)
	state := t.TempDir()
	patchDir := t.TempDir()
	fsuoWritePatch(t, filepath.Join(patchDir, "换一处.json"), "DUP=1", "DUP=2")
	patch := filepath.Join(patchDir, "换一处.json")
	abs := filepath.Join(repo, rel)

	// ③（负控 · 不给 --at）：两处命中 ⇒ rc=2 且判词报行号列表 ＋ `--at` 指路
	rc, _, errb := fsRunTest(t, repo, state, "write", rel, "--replace", patch, "--yes")
	if rc != 2 {
		t.Fatalf("不给 --at 两处命中 ⇒ rc=2：rc=%d stderr=%q", rc, errb)
	}
	if !strings.Contains(errb, "命中 2 处") || !strings.Contains(errb, "行号：2,4") {
		t.Errorf("判词要逐格报「命中 2 处，行号：2,4」：%q", errb)
	}
	if !strings.Contains(errb, "--at") {
		t.Errorf("判词要给 `--at` 指路：%q", errb)
	}
	if b, _ := os.ReadFile(abs); string(b) != orig {
		t.Fatalf("被拒那一档：件一个字节都不许动")
	}

	// ①（正控）：`--at 件:4` ⇒ 只改第 4 行、第 2 行逐字不变
	rc, out, errb := fsRunTest(t, repo, state, "write", rel, "--replace", patch, "--at", rel+":4", "--yes")
	if rc != 0 {
		t.Fatalf("`--at 件:4` ⇒ rc=0：rc=%d stdout=%q stderr=%q", rc, out, errb)
	}
	want := "第一行：抬头\nDUP=1\n第三行：中间\nDUP=2\n第五行：收尾\n"
	gotB, rerr := os.ReadFile(abs)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if got := string(gotB); got != want {
		t.Fatalf("`--at 件:4` 只许改第 4 行：got=%q want=%q", got, want)
	}
	if strings.Count(string(gotB), "DUP=1") != 1 || strings.Count(string(gotB), "DUP=2") != 1 {
		t.Errorf("第 2 行必须还是 DUP=1、第 4 行必须已变 DUP=2：%q", string(gotB))
	}
	if !strings.Contains(out, "定点替换") {
		t.Errorf("写成功行要点明模式（定点替换）：%q", out)
	}

	// ②-a（负控）：`--at` 指的那一行内容与 `old` 不符 ⇒ rc=2 逐格点名
	rc, _, errb = fsRunTest(t, repo, state, "write", rel, "--replace", patch, "--at", rel+":3", "--yes")
	if rc != 2 || !strings.Contains(errb, "第 1 格") || !strings.Contains(errb, "不符") {
		t.Errorf("`--at` 行内容不符 ⇒ rc=2 且逐格点名「不符」：rc=%d stderr=%q", rc, errb)
	}
	if b, _ := os.ReadFile(abs); string(b) != want {
		t.Errorf("被拒那一档：件一个字节都不许动")
	}

	// ②-b（负控）：行号越界 ⇒ rc=2 逐格点名「行号越界」
	rc, _, errb = fsRunTest(t, repo, state, "write", rel, "--replace", patch, "--at", rel+":99", "--yes")
	if rc != 2 || !strings.Contains(errb, "行号越界") {
		t.Errorf("`--at` 越界 ⇒ rc=2 且点名「行号越界」：rc=%d stderr=%q", rc, errb)
	}

	// ②-c（负控）：`--at` 点的不是本次改的件 ⇒ rc=2（✗ 换件改）
	rc, _, errb = fsRunTest(t, repo, state, "write", rel, "--replace", patch, "--at", "别的件.md:4", "--yes")
	if rc != 2 || !strings.Contains(errb, "不是本次改的件") {
		t.Errorf("`--at` 件名不符 ⇒ rc=2：rc=%d stderr=%q", rc, errb)
	}

	// ②-d（负控）：`--at` 给 2 个、补丁 1 格 ⇒ rc=2（按格顺序一一对应 · ✗ 猜配对）
	rc, _, errb = fsRunTest(t, repo, state, "write", rel, "--replace", patch, "--at", rel+":2", "--at", rel+":4", "--yes")
	if rc != 2 || !strings.Contains(errb, "一一对应") {
		t.Errorf("`--at` 数量 ≠ 补丁格数 ⇒ rc=2：rc=%d stderr=%q", rc, errb)
	}

	// ②-e（负控）：`--at` 不给 `--replace` ⇒ rc=2（整件写没有「哪一格」可点）
	rc, _, errb = fsRunTest(t, repo, state, "write", rel, "--content", "x", "--at", rel+":2", "--yes")
	if rc != 2 || !strings.Contains(errb, "只给 `--replace <补丁件>` 用") {
		t.Errorf("`--at` 无 `--replace` ⇒ rc=2：rc=%d stderr=%q", rc, errb)
	}
}

// TestFSWrite_ReplaceAt_SingleHitStillApplies —— ④：单处命中 ＋ `--at` ⇒ 正常改。
func TestFSWrite_ReplaceAt_SingleHitStillApplies(t *testing.T) {
	repo := t.TempDir()
	if r, err := filepath.EvalSymlinks(repo); err == nil {
		repo = r
	}
	rel := filepath.Join("项目文档", "唯一行.md")
	orig := "第一行：抬头\nUNIQUE=1\n第三行：收尾\n"
	mustWrite(t, filepath.Join(repo, rel), orig)
	patchDir := t.TempDir()
	fsuoWritePatch(t, filepath.Join(patchDir, "换唯一.json"), "UNIQUE=1", "UNIQUE=2")

	rc, out, errb := fsRunTest(t, repo, t.TempDir(), "write", rel,
		"--replace", filepath.Join(patchDir, "换唯一.json"), "--at", "唯一行.md:2", "--yes")
	if rc != 0 {
		t.Fatalf("单处命中 ＋ --at ⇒ rc=0：rc=%d stdout=%q stderr=%q", rc, out, errb)
	}
	b, err := os.ReadFile(filepath.Join(repo, rel))
	if err != nil {
		t.Fatal(err)
	}
	if want := "第一行：抬头\nUNIQUE=2\n第三行：收尾\n"; string(b) != want {
		t.Fatalf("只改第 2 行：got=%q want=%q", string(b), want)
	}
}

// TestFSWrite_ReplaceAt_MultiCellAnchoredToPreImage —— 多格 `--at`：行号一律按**改前**的件算。
// 第 1 格在靠前的行插了一行（`new` 带换行）⇒ 第 2 格的 `--at 件:4` 仍须点在**改前**的第 4 行，
// 而不是被前一格挪过之后的新第 4 行（✗ 逐格重切行 ⇒ 多格补丁会静默错行）。
func TestFSWrite_ReplaceAt_MultiCellAnchoredToPreImage(t *testing.T) {
	repo := t.TempDir()
	if r, err := filepath.EvalSymlinks(repo); err == nil {
		repo = r
	}
	rel := filepath.Join("项目文档", "多格.md")
	mustWrite(t, filepath.Join(repo, rel), "A\nB\nC\nDUP=1\nDUP=1\nE\n")
	patch := filepath.Join(t.TempDir(), "多格.json")
	mustWrite(t, patch, `[{"old":"B","new":"B\nINSERTED"},{"old":"DUP=1","new":"DUP=2"}]`+"\n")

	rc, out, errb := fsRunTest(t, repo, t.TempDir(), "write", rel, "--replace", patch,
		"--at", rel+":2", "--at", rel+":4", "--yes")
	if rc != 0 {
		t.Fatalf("两格 --at ⇒ rc=0：rc=%d stdout=%q stderr=%q", rc, out, errb)
	}
	b, err := os.ReadFile(filepath.Join(repo, rel))
	if err != nil {
		t.Fatal(err)
	}
	want := "A\nB\nINSERTED\nC\nDUP=2\nDUP=1\nE\n"
	if string(b) != want {
		t.Fatalf("第 2 格必须按**改前**第 4 行定位：got=%q want=%q", string(b), want)
	}
}
