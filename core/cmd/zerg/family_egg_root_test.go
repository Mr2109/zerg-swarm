package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// TestEggStoreRoot_Precedence —— 卵库根优先级：--root > ZERG_EGG_ROOT > ~/.zerg/eggs。
// 为什么要它：根盘装不下一枚 95GB 的蛋（实测 no space left on device），
// 而 eggstore 拒绝「根是符号链接」⇒ 软链不是解法，必须能显式指定真目录。
func TestEggStoreRoot_Precedence(t *testing.T) {
	dir := t.TempDir()
	envRoot := filepath.Join(dir, "big-disk", "eggs")
	flagRoot := filepath.Join(dir, "flag", "eggs")

	// ① 都没有 ⇒ 缺省 ~/.zerg/eggs
	os.Unsetenv("ZERG_EGG_ROOT")
	inv := &invocation{kv: map[string][]string{}}
	root, src, rc := eggStoreRoot(inv, &bytes.Buffer{})
	if rc != exitOK {
		t.Fatalf("缺省应成功，rc=%d", rc)
	}
	home, _ := os.UserHomeDir()
	if want := filepath.Join(home, ".zerg", "eggs"); root != want {
		t.Fatalf("缺省根 = %s，期望 %s", root, want)
	}
	if src == "" {
		t.Fatal("来源说明不该为空")
	}

	// ② 只有环境变量 ⇒ 用环境变量
	t.Setenv("ZERG_EGG_ROOT", envRoot)
	root, src, rc = eggStoreRoot(inv, &bytes.Buffer{})
	if rc != exitOK || root != envRoot {
		t.Fatalf("环境变量根 = %s(rc=%d)，期望 %s", root, rc, envRoot)
	}
	if src != "环境变量 ZERG_EGG_ROOT" {
		t.Fatalf("来源说明 = %q", src)
	}

	// ③ --root 压过环境变量
	inv2 := &invocation{kv: map[string][]string{"--root": {flagRoot}}}
	root, src, rc = eggStoreRoot(inv2, &bytes.Buffer{})
	if rc != exitOK || root != flagRoot {
		t.Fatalf("--root = %s(rc=%d)，期望 %s", root, rc, flagRoot)
	}
	if src != "--root" {
		t.Fatalf("来源说明 = %q", src)
	}
}
