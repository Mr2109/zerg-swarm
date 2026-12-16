package api

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLinkSiblingPathDeps —— 试点 F：树内为仓外 path 依赖补软链。
func TestLinkSiblingPathDeps(t *testing.T) {
	base := t.TempDir()
	repo := filepath.Join(base, "Zerg")
	wt := filepath.Join(base, "zerg-wt", "branch-1")
	sib := filepath.Join(base, "Zerg-docs")
	for _, d := range []string{repo, wt, sib} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 仓根的 Cargo.toml 声明一个兄弟仓 path 依赖
	manifest := "[patch.\"*\"]\nZerg-docs = { path = \"../Zerg-docs\" }\n"
	if err := os.WriteFile(filepath.Join(repo, "Cargo.toml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	n := linkSiblingPathDeps(repo, wt)
	if n != 1 {
		t.Fatalf("应补 1 条软链，实际 %d", n)
	}
	linkAt := filepath.Join(wt, "../Zerg-docs")
	linkAt = filepath.Clean(linkAt)
	dst, err := os.Readlink(linkAt)
	if err != nil {
		t.Fatalf("树内软链不存在：%v", err)
	}
	want := filepath.Clean(sib)
	if real, err := filepath.EvalSymlinks(want); err == nil {
		want = real // macOS：/var → /private/var
	}
	if dst != want {
		t.Fatalf("软链指向 %s，期望 %s", dst, want)
	}
	if _, err := os.Stat(filepath.Join(linkAt, ".")); err != nil {
		t.Fatalf("经软链访问兄弟仓失败：%v", err)
	}
}

// TestLinkSiblingPathDeps_NoSiblingOnDisk —— 兄弟仓不在本机 ⇒ 不造假目录、只返回 0。
func TestLinkSiblingPathDeps_NoSiblingOnDisk(t *testing.T) {
	base := t.TempDir()
	repo := filepath.Join(base, "Zerg")
	wt := filepath.Join(base, "zerg-wt", "b1")
	for _, d := range []string{repo, wt} {
		_ = os.MkdirAll(d, 0o755)
	}
	_ = os.WriteFile(filepath.Join(repo, "Cargo.toml"),
		[]byte("[patch]\nx = { path = \"../missing\" }\n"), 0o644)
	if n := linkSiblingPathDeps(repo, wt); n != 0 {
		t.Fatalf("兄弟仓缺失时不该补链，实际 %d", n)
	}
	if _, err := os.Lstat(filepath.Join(wt, "..", "missing")); err == nil {
		t.Fatal("不该凭空造出兄弟仓目录")
	}
}
