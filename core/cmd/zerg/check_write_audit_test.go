package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestCheckWriteAuditGateMain —— 门 check-write-audit 的三态：
// 漏审计 ⇒ 红；审计账里有该件 ⇒ 绿；基线豁免 ⇒ 绿。
// 注意：审计账必须落在**仓外**，否则它自己就是一条「未审计的改动件」，把用例带红（本版修）。
func TestCheckWriteAuditGateMain(t *testing.T) {
	setupRepo := func(t *testing.T) string {
		t.Helper()
		dir := t.TempDir()
		origDir, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chdir(origDir) })

		for _, args := range [][]string{
			{"init"},
			{"-c", "user.email=t@t", "-c", "user.name=t", "add", "tracked.txt"},
			{"-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false", "commit", "-m", "init"},
		} {
			if err := os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("original\n"), 0644); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("modified\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chdir(dir); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	// 审计账放仓外：仓内文件一律会被 git status 看见
	outsideAudit := func(t *testing.T) string {
		t.Helper()
		return filepath.Join(t.TempDir(), "audit.jsonl")
	}

	t.Run("empty_audit_returns_1", func(t *testing.T) {
		setupRepo(t)
		auditFile := outsideAudit(t)
		if err := os.WriteFile(auditFile, []byte(""), 0644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("ZERG_EDIT_AUDIT", auditFile)
		if rc := checkWriteAuditGateMain(io.Discard, io.Discard, nil); rc != 1 {
			t.Fatalf("expected rc=1, got %d", rc)
		}
	})

	t.Run("audit_match_returns_0", func(t *testing.T) {
		setupRepo(t)
		auditFile := outsideAudit(t)
		entry := `{"event":"fs_file_written","fs_path":"tracked.txt"}`
		if err := os.WriteFile(auditFile, []byte(entry+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("ZERG_EDIT_AUDIT", auditFile)
		if rc := checkWriteAuditGateMain(io.Discard, io.Discard, nil); rc != 0 {
			t.Fatalf("expected rc=0, got %d", rc)
		}
	})

	t.Run("baseline_exempt_returns_0", func(t *testing.T) {
		dir := setupRepo(t)
		auditFile := outsideAudit(t)
		if err := os.WriteFile(auditFile, []byte(""), 0644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("ZERG_EDIT_AUDIT", auditFile)

		baselineDir := filepath.Join(dir, "core", "internal", "contract")
		if err := os.MkdirAll(baselineDir, 0755); err != nil {
			t.Fatal(err)
		}
		// 基线件自己是新写的仓内文件 ⇒ 也必须列进去，否则它自己就判红
		baseline := `{"files":["tracked.txt","core/internal/contract/write-audit-baseline.json"]}`
		if err := os.WriteFile(filepath.Join(baselineDir, "write-audit-baseline.json"), []byte(baseline), 0644); err != nil {
			t.Fatal(err)
		}
		if rc := checkWriteAuditGateMain(io.Discard, io.Discard, nil); rc != 0 {
			t.Fatalf("expected rc=0, got %d", rc)
		}
	})
}
