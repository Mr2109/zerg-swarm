// check_egg_baseline_test.go —— GAP-20261122-02 底线四件的判据必须真跑（✗ 不许「SKIP 当 PASS」）。
package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestCebEngineProbe 三态：
//
//	① 无 engine/ ⇒ (false, "no-engine")：记「不适用」，✗ 不当通过
//	② 有可执行件但无 loader ⇒ 不过（gemma 那枚蛋的假绿现场）
//	③ 有可执行件且 loader 在 ⇒ 过
func TestCebEngineProbe(t *testing.T) {
	// ①
	empty := t.TempDir()
	if ok, why := cebEngineProbe(empty); ok || why != "no-engine" {
		t.Fatalf("无 engine/ 应 (false,no-engine)，实得 (%v,%q)", ok, why)
	}
	// ② 只有 bin/，没有 loader
	noLoader := t.TempDir()
	bin := filepath.Join(noLoader, "engine", "linux-amd64", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "llama-server"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if ok, _ := cebEngineProbe(noLoader); ok {
		t.Fatal("缺 loader 的蛋不许判通过（旧判据的假绿现场）")
	}
	// ③ 可执行件 + loader
	full := t.TempDir()
	fbin := filepath.Join(full, "engine", "linux-amd64", "bin")
	flib := filepath.Join(full, "engine", "lib")
	for _, d := range []string{fbin, flib} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(fbin, "llama-server"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(flib, "ld-musl-x86_64.so.1"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, why := cebEngineProbe(full); !ok {
		t.Fatalf("引擎+loader 齐 应判通过，实得 why=%q", why)
	}
}
