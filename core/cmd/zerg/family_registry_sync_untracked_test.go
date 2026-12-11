package main

// family_registry_sync_untracked_test.go —— 自动补登**只认已跟踪/已暂存件**（2026-12-08 · 实测缺口）。
//
// 病：`repo commit` 跑门前会自动 `gate check sync-derivations --yes`（SD-10），它内含本命令
// ⇒ 只要往 `scripts/` 丢个**未跟踪**的临时件再跑一次提交门，该件就被静默写进 `scripts/公开标记.tsv`
// （第 3 列「自动补登 · 待人工确认用途」）；临时件一删，表里留下**悬空登记**（点名盘上没有的件），
// 下一道门（`TestScriptRegistrationRealRepoIsClean`）当场红。
//
// 牙：同一棵临时仓里，跟踪件进 `AddMarks`、未跟踪件进 `SkipUntracked`（✗ 进表）。

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func rsTestGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	c.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v：%v\n%s", args, err, out)
	}
}

func TestRegistrySyncSkipsUntrackedScripts(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("本机没有 git ⇒ 该判据不适用")
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	// 登记表：只带表头（两件都缺行）
	if err := os.WriteFile(filepath.Join(root, "scripts", "公开标记.tsv"),
		[]byte("文件\tpublic\t理由\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 干跑语义表：本判据不关心，给个空对象即可（读不到会退 8）
	if err := os.MkdirAll(filepath.Join(root, "core", "internal", "contract"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "core", "internal", "contract", "dryrun-semantics.json"),
		[]byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tracked := filepath.Join(root, "scripts", "tracked.sh")
	untracked := filepath.Join(root, "scripts", "probe_untracked.sh")
	for _, p := range []string{tracked, untracked} {
		if err := os.WriteFile(p, []byte("#!/bin/sh\necho hi\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	rsTestGit(t, root, "init", "-q")
	rsTestGit(t, root, "add", "scripts/公开标记.tsv", "scripts/tracked.sh")

	plan, err := rsBuildPlan(root)
	if err != nil {
		t.Fatalf("rsBuildPlan：%v", err)
	}
	gotAdd := plan.AddMarks
	gotSkip := plan.SkipUntracked

	hasTracked, hasUntracked := false, false
	for _, ln := range gotAdd {
		if strings.HasPrefix(ln, "scripts/tracked.sh") {
			hasTracked = true
		}
		if strings.HasPrefix(ln, "scripts/probe_untracked.sh") {
			hasUntracked = true
		}
	}
	if !hasTracked {
		t.Errorf("已跟踪件必须补登（AddMarks 里没它）：%v", gotAdd)
	}
	if hasUntracked {
		t.Errorf("**未跟踪件不许补登**（会被写进公开标记表、件一删就成悬空登记）：%v", gotAdd)
	}
	if len(gotSkip) != 1 || gotSkip[0] != "scripts/probe_untracked.sh" {
		t.Errorf("未跟踪件必须进 SkipUntracked 清单（供人面报一行），实测：%v", gotSkip)
	}
}
