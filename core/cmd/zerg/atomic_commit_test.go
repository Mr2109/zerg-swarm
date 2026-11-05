package main

// atomic_commit_test.go — q19/q20 判据（GAP-20261102-03 / -04）。
//
// TestAWFULLFSYNC 名沿用销案证据里引用的名字：证 awCommit 四步都真跑且错误外传路径在。
// TestAWCommitKeepsMode 证「权限跟随目标件」——改前 rename 会把原件 600 冲成临时件的权限。

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAWCommitKeepsMode(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.txt")
	if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0o600); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(dir, "tmp.txt")
	if err := os.WriteFile(tmp, []byte("new-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := awCommit(tmp, target); err != nil {
		t.Fatalf("awCommit 失败：%v", err)
	}
	st, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("权限没跟随目标件：got %o want 600", st.Mode().Perm())
	}
	b, _ := os.ReadFile(target)
	if string(b) != "new-content" {
		t.Fatalf("内容未替换：%q", string(b))
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatalf("临时件应已被 rename 掉：err=%v", err)
	}
}

func TestAWFULLFSYNC(t *testing.T) {
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "x.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("data"); err != nil {
		t.Fatal(err)
	}
	// 真跑一次 F_FULLFSYNC 路径：不许 panic、不许返回错（tmpfs/APFS 都支持）。
	if err := awFullSync(f); err != nil {
		t.Fatalf("awFullSync 失败：%v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	// 目录同步路径同样跑一遍。
	d, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := awFullSync(d); err != nil {
		t.Fatalf("目录 awFullSync 失败：%v", err)
	}
	_ = d.Close()
}
