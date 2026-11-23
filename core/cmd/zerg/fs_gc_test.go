package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// gcPartFixture —— 在 dir 下造一个过期 mtime 的 .part（一年前）+ 其 .lock。
// 返回 .part 的盘上路径（供「件是否还在」断言）。
func gcPartFixture(t *testing.T, dir string) string {
	t.Helper()
	part := filepath.Join(dir, "abc.part")
	if err := os.WriteFile(part, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-365 * 24 * time.Hour)
	if err := os.Chtimes(part, old, old); err != nil {
		t.Fatal(err)
	}
	// GC 一并处理 .lock/.manifest；这里补一枚 .lock 让它更像真续写孤儿。
	_ = os.WriteFile(part+".lock", nil, 0o644)
	return part
}

func gcInv(dir string, ttl string, dryRun, yes bool) *invocation {
	inv := &invocation{path: []string{"fs", "xfer", "gc"}, args: []string{dir}, kv: map[string][]string{}}
	if ttl != "" {
		inv.kv["--ttl"] = []string{ttl}
	}
	inv.dryRun = dryRun
	inv.yes = yes
	return inv
}

// TestFSXferGcDryRunKeeps：造一个过期 .part ⇒ --dry-run 后件仍在。
func TestFSXferGcDryRunKeeps(t *testing.T) {
	dir := t.TempDir()
	part := gcPartFixture(t, dir)

	inv := gcInv(dir, "", true, false)
	var out, errOut bytes.Buffer
	rc := cmdFSXferGc(inv, &out, &errOut)
	if rc != exitOK {
		t.Fatalf("dry-run rc=%d（want %d）· stderr=%q", rc, exitOK, errOut.String())
	}
	if _, err := os.Stat(part); err != nil {
		t.Fatalf("dry-run 后 .part 仍在 ⇒ 应为真文件一字不动：err=%v", err)
	}
}

// TestFSXferGcRequiresYes：不带 --yes ⇒ 退 2。
func TestFSXferGcRequiresYes(t *testing.T) {
	dir := t.TempDir()
	part := gcPartFixture(t, dir)

	inv := gcInv(dir, "0s", false, false)
	var out, errOut bytes.Buffer
	rc := cmdFSXferGc(inv, &out, &errOut)
	if rc != exitUsage {
		t.Fatalf("rc=%d（want %d=exitUsage）· stderr=%q", rc, exitUsage, errOut.String())
	}
	if _, err := os.Stat(part); err != nil {
		t.Fatalf("未带 --yes 却删了 .part：err=%v", err)
	}
}

// TestFSXferGcRemoves：带 --yes + ttl=0s ⇒ .part 被删。
func TestFSXferGcRemoves(t *testing.T) {
	dir := t.TempDir()
	part := gcPartFixture(t, dir)

	inv := gcInv(dir, "0s", false, true)
	var out, errOut bytes.Buffer
	rc := cmdFSXferGc(inv, &out, &errOut)
	if rc != exitOK {
		t.Fatalf("rc=%d（want %d）· stderr=%q", rc, exitOK, errOut.String())
	}
	if _, err := os.Stat(part); err == nil {
		t.Fatalf("带 --yes 未删 .part")
	}
	if !strings.Contains(out.String(), "已清 1 件") {
		t.Fatalf("stdout 未报「已清 1 件」：%q", out.String())
	}
}
