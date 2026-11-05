package main

// audit_rotate_test.go — q18 判据（GAP-20261102-01）。
//
// 判据：写前量大小 → 超 8 MiB 先滚成 .1（顺移、删超期），**再**追加新行。
// 为什么这样判：审计是 append-only，若无轮转，单件无限长大（读它先读全文）。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditRotateWhenOversize(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "edit_audit.jsonl")

	// 造一个刚好超过 8 MiB 的审计件
	big := strings.Repeat("x", auditRotateBytes+1024)
	if err := os.WriteFile(path, []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}

	l := fsWriteAuditLine{
		At:      "2026-11-04T00:00:00Z",
		Event:   "fs_file_written",
		FsPath:  "core/go.mod",
		FsAfter: "deadbeef",
		FsCmd:   "fs write",
	}
	if err := fsWriteAppendAudit(path, l); err != nil {
		t.Fatalf("写审计失败：%v", err)
	}

	// ① 必须滚出 .1
	if fi, err := os.Stat(path + ".1"); err != nil {
		t.Fatalf("没有滚出 .1：%v", err)
	} else if fi.Size() != int64(len(big)) {
		t.Fatalf(".1 大小不对：%d", fi.Size())
	}
	// ② 当前件只应有新写的那一行
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "xxxxx") {
		t.Fatalf("当前件还留着旧内容（轮转没做）")
	}
	if !strings.Contains(string(b), "fs_file_written") {
		t.Fatalf("新行没写进去：%q", string(b))
	}
}

func TestAuditRotateKeepsSmallFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "edit_audit.jsonl")
	if err := os.WriteFile(path, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	l := fsWriteAuditLine{At: "2026-11-04T00:00:00Z", Event: "fs_file_written",
		FsPath: "a", FsAfter: "b", FsCmd: "fs write"}
	if err := fsWriteAppendAudit(path, l); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".1"); !os.IsNotExist(err) {
		t.Fatalf("小文件不该轮转")
	}
	b, _ := os.ReadFile(path)
	if n := strings.Count(string(b), "\n"); n != 2 {
		t.Fatalf("应有 2 行（旧 1 + 新 1），实得 %d", n)
	}
}
