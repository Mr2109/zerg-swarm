package api

import (
	"path/filepath"
	"testing"
)

func TestWeightsDir(t *testing.T) {
	// 1. env 非空 ⇒ 原样返回
	t.Setenv(weightsDirEnv, "/tmp/zz-weights")
	if got := weightsDir(); got != "/tmp/zz-weights" {
		t.Fatalf("assert1: want %q, got %q", "/tmp/zz-weights", got)
	}

	// 2. 首尾空白被 Trim
	t.Setenv(weightsDirEnv, "  /tmp/pad  ")
	if got := weightsDir(); got != "/tmp/pad" {
		t.Fatalf("assert2: want %q, got %q", "/tmp/pad", got)
	}

	// 3. env 空 ⇒ 按 HOME 推
	t.Setenv(weightsDirEnv, "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	want := filepath.Join(home, "models")
	if got := weightsDir(); got != want {
		t.Fatalf("assert3: want %q, got %q", want, got)
	}
}
