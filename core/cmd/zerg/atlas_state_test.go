package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestAtlasStateDirHonoursStateDir —— ZERG_STATE_DIR 一改，atlas 根必须跟着走。
// 这是「同一状态双份」的回归锁：改前硬编码 ~/.zerg/state/atlas，隔离测试会写真机盘。
func TestAtlasStateDirHonoursStateDir(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", tmp)
	got := atlasStateDir()
	want := filepath.Join(tmp, "atlas")
	if got != want {
		t.Fatalf("应跟随 ZERG_STATE_DIR：got=%q want=%q", got, want)
	}
}

// TestAtlasStateDirDefaultUnchanged —— 不设变量时仍是 <家>/.zerg/state/atlas（缺省口径一字不动）。
// 用 t.Setenv("") 而不是 os.Unsetenv：前者跑完自动复原，防前序用例把变量留在进程里。
func TestAtlasStateDirDefaultUnchanged(t *testing.T) {
	t.Setenv("ZERG_STATE_DIR", "")
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("取不到家目录：%v", err)
	}
	got := atlasStateDir()
	want := filepath.Join(home, ".zerg", "state", "atlas")
	if got != want {
		t.Fatalf("缺省口径变了：got=%q want=%q", got, want)
	}
}
