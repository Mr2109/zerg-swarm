package backend

// egg_main_weight_test.go — GAP-20261101-06 判据：蛋展开目录里的主权重解析。
//
// 规则（不做猜测）：model.gguf 优先；否则目录根下唯一的 *.gguf；再不然返回 ""（拒孵）。

import (
	"os"
	"path/filepath"
	"testing"
)

func writeF(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
		t.Fatalf("写测试件失败: %v", err)
	}
}

func TestEggMainWeightFile_ModelGgufWins(t *testing.T) {
	dir := t.TempDir()
	writeF(t, dir, "model.gguf")
	writeF(t, dir, "mmproj.gguf")
	if got, want := eggMainWeightFile(dir), filepath.Join(dir, "model.gguf"); got != want {
		t.Fatalf("应取 model.gguf，实得 %q", got)
	}
}

func TestEggMainWeightFile_SingleGgufFallback(t *testing.T) {
	dir := t.TempDir()
	writeF(t, dir, "weights-q4.gguf")
	if got, want := eggMainWeightFile(dir), filepath.Join(dir, "weights-q4.gguf"); got != want {
		t.Fatalf("唯一 gguf 应被采用，实得 %q", got)
	}
}

func TestEggMainWeightFile_AmbiguousOrEmpty(t *testing.T) {
	dir := t.TempDir()
	writeF(t, dir, "a.gguf")
	writeF(t, dir, "b.gguf")
	if got := eggMainWeightFile(dir); got != "" {
		t.Fatalf("多个 gguf 且无 model.gguf 时应返回空（拒孵），实得 %q", got)
	}
	if got := eggMainWeightFile(t.TempDir()); got != "" {
		t.Fatalf("空目录应返回空，实得 %q", got)
	}
	if got := eggMainWeightFile(""); got != "" {
		t.Fatalf("空 root 应返回空，实得 %q", got)
	}
}
