// egg_v3_pack_space_test.go —— T17：空间不够 ⇒ **打包前就拒**、且**不留半成品**。
//
// 为什么要有它：真验这条要有「一块小盘」（root/tmpfs），环境依赖重、不可回归。
// 处置（B 方案 · 2026-11-22 拍板）：把「可用空间」取数面抽成可注入的 `zegFreeBytesFn`，
// 单测直接喂假值 —— 判据（`need = 2×total + align + 16MiB`）照真跑，一行不松。
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestZegV3CheckFreeSpace_T17(t *testing.T) {
	src := t.TempDir()
	// 源：两个文件共 8 KiB（对齐 4096）
	if err := os.WriteFile(filepath.Join(src, "a.bin"), make([]byte, 4096), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "b.bin"), make([]byte, 4096), 0o644); err != nil {
		t.Fatal(err)
	}
	const total = int64(8192)
	const align = int64(4096)
	need := 2*total + align + (16 << 20)

	old := zegFreeBytesFn
	defer func() { zegFreeBytesFn = old }()

	egg := filepath.Join(t.TempDir(), "out.egg")

	// ① 差 1 字节 ⇒ 必拒，且点名词是「空间不够」
	zegFreeBytesFn = func(string) (int64, error) { return need - 1, nil }
	err := zegV3CheckFreeSpace(src, egg, align)
	if err == nil {
		t.Fatalf("空间差 1 字节应拒，实得 nil")
	}
	if !strings.Contains(err.Error(), "空间不够") {
		t.Fatalf("拒执判词应点名「空间不够」，实得：%v", err)
	}
	// ② 拒执后**不许留半成品**
	if _, statErr := os.Stat(egg); statErr == nil {
		t.Fatalf("拒执后不许留下输出件：%s 存在", egg)
	}
	// ③ 恰好够 ⇒ 放行（边界值不算不够）
	zegFreeBytesFn = func(string) (int64, error) { return need, nil }
	if err := zegV3CheckFreeSpace(src, egg, align); err != nil {
		t.Fatalf("可用空间恰等于 need 应放行，实得：%v", err)
	}
	// ④ 取数面报错 ⇒ fail-closed（不许在未知空间上打包）
	zegFreeBytesFn = func(string) (int64, error) { return 0, os.ErrPermission }
	if err := zegV3CheckFreeSpace(src, egg, align); err == nil {
		t.Fatalf("可用空间读不到应 fail-closed，实得 nil")
	}
}
