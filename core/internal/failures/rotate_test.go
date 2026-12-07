// rotate_test.go — Q1（2026-12-07）：账本轮转必须真搬文件、按档下移、最旧丢弃。
//
// 全部用**真实临时文件**跑（✗ mock）：轮转是文件系统语义，mock 验不出 rename 顺序。
// 负控（父代）：把 rotateIfNeeded 的 Stat 比较改成 `fi.Size() > maxBytes*10` ⇒ 本测试必红。
package failures

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRotateIfNeededMovesAndDrops(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ledger.jsonl")

	// 第一代：写满超限内容
	if err := os.WriteFile(path, []byte("GEN1-"+string(make([]byte, 200))), 0o644); err != nil {
		t.Fatal(err)
	}
	// 上限故意设小（100B），便于真搬
	rotateIfNeeded(path, 100, 2)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("轮转后原文件应不存在（应被 rename 成 .1）")
	}
	if b, err := os.ReadFile(path + ".1"); err != nil || len(b) < 200 {
		t.Fatalf(".1 应保有第一代内容：err=%v len=%d", err, len(b))
	}

	// 第二代：再写满 ⇒ .1 → .2，新 .1 是第二代
	if err := os.WriteFile(path, []byte("GEN2-"+string(make([]byte, 200))), 0o644); err != nil {
		t.Fatal(err)
	}
	rotateIfNeeded(path, 100, 2)
	if b, _ := os.ReadFile(path + ".1"); string(b[:5]) != "GEN2-" {
		t.Fatalf(".1 应是最新的第二代，实得前缀 %q", string(b[:min(5, len(b))]))
	}
	if b, _ := os.ReadFile(path + ".2"); string(b[:5]) != "GEN1-" {
		t.Fatalf(".2 应是第一代，实得前缀 %q", string(b[:min(5, len(b))]))
	}

	// 第三代：maxBackup=2 ⇒ 第一代(.2)被丢弃，不许无限增长
	if err := os.WriteFile(path, []byte("GEN3-"+string(make([]byte, 200))), 0o644); err != nil {
		t.Fatal(err)
	}
	rotateIfNeeded(path, 100, 2)
	if _, err := os.Stat(path + ".3"); !os.IsNotExist(err) {
		t.Fatalf("maxBackup=2 时不该出现 .3 档")
	}
	if b, _ := os.ReadFile(path + ".2"); string(b[:5]) != "GEN2-" {
		t.Fatalf(".2 应是第二代（第一代已被丢弃），实得前缀 %q", string(b[:min(5, len(b))]))
	}
}

// 未超限时一个字节都不许动（防"每写一条就滚一档"）。
func TestRotateIfNeededNoopUnderLimit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ledger.jsonl")
	want := []byte("small\n")
	if err := os.WriteFile(path, want, 0o644); err != nil {
		t.Fatal(err)
	}
	rotateIfNeeded(path, 1024, 3)
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("未超限时原文件不该被搬走：%v", err)
	}
	if string(got) != string(want) {
		t.Fatalf("内容被改动：%q", got)
	}
	if _, err := os.Stat(path + ".1"); !os.IsNotExist(err) {
		t.Fatalf("未超限时不该产生 .1 档")
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
