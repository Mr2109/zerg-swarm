package api

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestArtifactPathAllowed —— 仓内可、/tmp 不可、相对上跳不可。
func TestArtifactPathAllowed(t *testing.T) {
	repo := stepRepoRoot()
	if ArtifactPathAllowed("task-1", "/tmp/x.md") {
		t.Fatalf("/tmp 不该允许")
	}
	if ArtifactPathAllowed("task-1", "../outside.md") {
		t.Fatalf("相对上跳不该允许")
	}
	if repo != "" && !ArtifactPathAllowed("task-1", filepath.Join(repo, "core", "x.go")) {
		t.Fatalf("仓内路径应允许：repo=%s", repo)
	}
	if ArtifactPathAllowed("task-1", "") {
		t.Fatalf("空路径不该允许")
	}
	workDir := filepath.Join(taskWorkRoot(), "task-9", "step-1.md")
	if !ArtifactPathAllowed("task-9", workDir) {
		t.Fatalf("本任务工作目录应允许：%s", workDir)
	}
	if ArtifactPathAllowed("task-8", workDir) {
		t.Fatalf("别任务的工作目录不该允许")
	}
}

// TestArtifactStale —— mtime 早于 attempt 起点 ⇒ 旧产物，不认。
func TestArtifactStale(t *testing.T) {
	p := filepath.Join(t.TempDir(), "old.md")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatalf("夹具写失败：%v", err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatalf("改 mtime 失败：%v", err)
	}
	attemptStart := time.Now().Add(-time.Minute)
	if ArtifactFresh(p, attemptStart) {
		t.Fatalf("旧产物不该算本 attempt 的产物")
	}
	if err := os.Chtimes(p, time.Now(), time.Now()); err != nil {
		t.Fatalf("刷新 mtime 失败：%v", err)
	}
	if !ArtifactFresh(p, attemptStart) {
		t.Fatalf("新产物应算本 attempt 的产物")
	}
}

