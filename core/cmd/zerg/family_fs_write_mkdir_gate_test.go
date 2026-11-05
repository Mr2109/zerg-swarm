// family_fs_write_mkdir_gate_test.go —— `GAP-20261024-03` 的「自动建父目录 **不放宽写闸**」判据链。
//
// 为什么另起一件（而不是塞进 `family_fs_tools_test.go`）：那一件的 `fsRunTest` 是**进程内**调用，
// 落在「测试进程豁免」那一格里 —— 它能证「自动建目录 + 状态目录可写」，但**证不了**
// 「仓内那道角色闸在自动建目录之后仍有牙」。本件跑**真二进制**（`/bin/sh` 父进程 = 子代理
// 在 bash 下直写的那一态），四段成链：
//
//	① 仓内**新目录**件 + bash 父进程 ⇒ 角色闸先拒（rc=2）· **一个目录都不建** · 审计零行；
//	② 同一发只加 `--by subagent:<id>`、不注入 session ⇒ rc=2 且点名 `ZERG_SUBAGENT_SESSION` · 仍零目录；
//	③ 状态目录里的新目录 + bash 父进程 ⇒ rc=2 —— **允许根变宽 ≠ 角色闸变宽** · 状态目录零目录；
//	④ 注入 session 的正门 ⇒ 两条（仓内 / 状态目录）都 rc=0 · 父链真建 · 字节一致 · 审计各一行。
//
// 判据全部落**真二进制 + 临时仓/临时状态目录**（✗ 不碰真仓 · ✗ 不碰真账）。
package main_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fswmgAbsent —— 断言这些**目录**都不存在（「建目录发生在闸之后」的硬证据）。
func fswmgAbsent(t *testing.T, dirs ...string) {
	t.Helper()
	for _, d := range dirs {
		if _, err := os.Stat(d); err == nil {
			t.Fatalf("✗ 被拒的那一发不许建目录（建了：%s）", d)
		} else if !os.IsNotExist(err) {
			t.Fatalf("判目录存在性时出错（%s）：%v", d, err)
		}
	}
}

// fswmgDirPermOK —— 建的父链要给属主 rwx（0o755 口径 · umask 后仍 ≥0o700）。
func fswmgDirPermOK(t *testing.T, d string) {
	t.Helper()
	st, err := os.Stat(d)
	if err != nil || !st.IsDir() {
		t.Fatalf("父链要真建出来（%s）：err=%v", d, err)
	}
	if st.Mode().Perm()&0o700 != 0o700 {
		t.Errorf("建的目录要给属主 rwx：%s = %#o", d, st.Mode().Perm())
	}
}

func TestFSWrite_AutoMkdirAfterGate(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("没有 /bin/sh ⇒ 跑不出「bash 父进程」这一档")
	}
	bin := fscBinary(t)
	repo, state, lockDir := t.TempDir(), t.TempDir(), t.TempDir()
	fscWriteFile(t, filepath.Join(repo, "core", "internal", "version", "version.go"), "package version\n")
	base := fscCleanEnv(
		"ZERG_REPO="+repo,
		"ZERG_STATE_DIR="+state,
		"ZERG_GATE_LOCK_DIR="+lockDir, // 空目录 ⇒「门在跑」那一格不干扰本链
		"ZERG_HOST=testhost",
	)

	rel := filepath.Join("交付物", "20261105", "件.md")
	body := "自动建目录探针\n第二行\n"
	repoDirs := []string{
		filepath.Join(repo, "交付物"),
		filepath.Join(repo, "交付物", "20261105"),
	}

	// ① bash 直写仓内**新目录**里的件 ⇒ 角色闸先拒：rc=2 · 目录一个都不建 · 审计零行。
	rc, out, errb := fscSh(t, bin, base, "fs", "write", rel, "--content", body, "--yes")
	if rc != 2 {
		t.Fatalf("bash 写仓内新目录 ⇒ rc=2：rc=%d stdout=%q stderr=%q", rc, out, errb)
	}
	if !strings.Contains(errb, "虫族对话") || !strings.Contains(errb, "当前父进程") {
		t.Errorf("① 要落在**角色闸**这一档（点名父进程 + 只许虫族对话）：%q", errb)
	}
	if strings.Contains(errb, "已建父目录") {
		t.Errorf("① 被拒的那一发不许留下建目录痕：%q", errb)
	}
	fswmgAbsent(t, repoDirs...)
	if rows := fscAuditRows(t, state); len(rows) != 0 {
		t.Fatalf("① 被拒的写不许留审计行：%v", rows)
	}

	// ② 只加 `--by subagent:<id>`、不注入 session ⇒ 仍拒（点名变量）· 仍零目录。
	rc, out, errb = fscSh(t, bin, base, "fs", "write", rel,
		"--content", body, "--by", "subagent:gap-mkdir-08", "--yes")
	if rc != 2 {
		t.Fatalf("② 缺 session ⇒ rc=2：rc=%d stdout=%q stderr=%q", rc, out, errb)
	}
	if !strings.Contains(errb, "ZERG_SUBAGENT_SESSION") {
		t.Errorf("② 拒执文案必须点名 ZERG_SUBAGENT_SESSION：%q", errb)
	}
	fswmgAbsent(t, repoDirs...)
	if rows := fscAuditRows(t, state); len(rows) != 0 {
		t.Fatalf("② 被拒的写不许留审计行：%v", rows)
	}

	// ③ 状态目录（默认允许根之一）里的新目录 + bash 直写 ⇒ 仍 rc=2：
	//    允许根只是「哪棵树可碰」，角色闸一条不减 —— 也仍然一个目录都不建。
	stateTarget := filepath.Join(state, "交付物", "回执.txt")
	stateDirs := []string{
		filepath.Join(state, "交付物"),
	}
	rc, out, errb = fscSh(t, bin, base, "fs", "write", stateTarget, "--content", body, "--yes")
	if rc != 2 {
		t.Fatalf("③ bash 写状态目录 ⇒ rc=2（角色闸不减）：rc=%d stdout=%q stderr=%q", rc, out, errb)
	}
	if !strings.Contains(errb, "虫族对话") {
		t.Errorf("③ 拒执必须落在**角色闸**这一档（不是「不在允许根内」）：%q", errb)
	}
	if strings.Contains(errb, "目标不在允许根内") {
		t.Errorf("③ 状态目录已在允许根内 ⇒ 拒执不该是「不在允许根内」：%q", errb)
	}
	fswmgAbsent(t, stateDirs...)
	if rows := fscAuditRows(t, state); len(rows) != 0 {
		t.Fatalf("③ 被拒的写不许留审计行：%v", rows)
	}

	// ④ 正门（注入 session）⇒ 仓内 + 状态目录两条都放行；父链真建（0o755 口径）· 字节一致 · 审计各一行。
	env := append(append([]string{}, base...), "ZERG_SUBAGENT_SESSION=sess-gap-20261024-03")
	rc, out, errb = fscSh(t, bin, env, "fs", "write", rel,
		"--content", body, "--by", "subagent:gap-mkdir-08", "--yes")
	if rc != 0 {
		t.Fatalf("④ 仓内新目录正门写 ⇒ rc=0：rc=%d stdout=%q stderr=%q", rc, out, errb)
	}
	if got, rerr := os.ReadFile(filepath.Join(repo, rel)); rerr != nil || string(got) != body {
		t.Fatalf("④ 仓内写后读回要字节一致：err=%v got=%q want=%q", rerr, got, body)
	}
	if !strings.Contains(errb, "已建父目录") {
		t.Errorf("④ 建目录要留痕（stderr 一句「已建父目录」）：%q", errb)
	}
	for _, d := range repoDirs {
		fswmgDirPermOK(t, d)
	}

	rc, out, errb = fscSh(t, bin, env, "fs", "write", stateTarget,
		"--content", body, "--by", "subagent:gap-mkdir-08", "--yes")
	if rc != 0 {
		t.Fatalf("④ 状态目录新目录正门写 ⇒ rc=0：rc=%d stdout=%q stderr=%q", rc, out, errb)
	}
	if got, rerr := os.ReadFile(stateTarget); rerr != nil || string(got) != body {
		t.Fatalf("④ 状态目录件要真落盘、字节一致：err=%v got=%q", rerr, got)
	}
	if !strings.Contains(errb, "仓外的**允许根**") {
		t.Errorf("④ 写仓外允许根要出声：%q", errb)
	}
	fswmgDirPermOK(t, filepath.Join(state, "交付物"))

	rows := fscAuditRows(t, state)
	if len(rows) != 2 {
		t.Fatalf("④ 应有且只有 2 条审计行（① ② ③ 都不许留痕），实得 %d：%v", len(rows), rows)
	}
	if rows[0]["fs_path"] != filepath.ToSlash(rel) || rows[0]["actor"] != "gap-mkdir-08" ||
		rows[0]["session"] != "sess-gap-20261024-03" {
		t.Errorf("④ 仓内那一行的 fs_path 要仍是**仓内相对**、actor/session 同源：%v", rows[0])
	}
	if rows[1]["fs_path"] != filepath.ToSlash(stateTarget) {
		t.Errorf("④ 状态目录那一行的 fs_path 要是**绝对落点**：%v（want %s）", rows[1]["fs_path"], stateTarget)
	}
}
