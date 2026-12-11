package statepath

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSameVolumeTempDir(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !SameVolume(dir, f) {
		t.Fatalf("同目录两路径应判同卷：%s vs %s", dir, f)
	}
}

func TestVolumeKeyOfMissingUsesParent(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "not-yet-created", "x.txt")
	k1, err := VolumeKeyOf(missing)
	if err != nil {
		t.Fatalf("目标未建时应取父目录判卷，得到错误 %v", err)
	}
	k2, err := VolumeKeyOf(dir)
	if err != nil || k1 != k2 {
		t.Fatalf("父目录卷号应等于目录卷号：%d vs %d (%v)", k1, k2, err)
	}
	if SameVolume("", dir) {
		t.Fatal("空路径必须 fail-closed 判不同卷")
	}
}
