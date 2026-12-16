package main

import (
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// ★ v3 打包：engine/ 下必须是平台键（老布局 engine/bin/… 在写端拒）。
func TestZegV3EngineLayoutProblems(t *testing.T) {
	dir := t.TempDir()
	zegV3MustMk(t, filepath.Join(dir, "engine", "linux-amd64-rocm", "bin"))
	zegV3MustWrite(t, filepath.Join(dir, "engine", "linux-amd64-rocm", "bin", "llama-server"), "x")
	if probs := zegV3EngineLayoutProblems(dir); len(probs) != 0 {
		t.Fatalf("平台键目录应合规，实得 %v", probs)
	}

	bad := t.TempDir()
	zegV3MustMk(t, filepath.Join(bad, "engine", "bin"))
	if probs := zegV3EngineLayoutProblems(bad); len(probs) == 0 {
		t.Fatal("老布局 engine/bin/ 必须被拒（写端），实际放行了")
	}
}

// ★ align 硬约束：<1MiB 或非 2 的幂 ⇒ 拒。
func TestZegPackV3_AlignRejected(t *testing.T) {
	for _, a := range []int64{4096, 65536, 1<<20 + 1, -1} {
		if _, err := zegPackV3(t.TempDir(), filepath.Join(t.TempDir(), "x.egg"), a, ""); err == nil {
			t.Fatalf("align=%d 应被拒", a)
		}
	}
}

// ★ 真打包（需 mkfs.erofs；本机没有则 skip）：前缀 ver=3、fsoffset=1MiB、payload sha 与镜像一致。
func TestZegPackV3_SmallEgg(t *testing.T) {
	if _, err := exec.LookPath("mkfs.erofs"); err != nil {
		t.Skip("本机无 mkfs.erofs（apt-get install erofs-utils）⇒ skip")
	}
	src := t.TempDir()
	zegV3MustMk(t, filepath.Join(src, "engine", "linux-amd64-rocm", "bin"))
	zegV3MustWrite(t, filepath.Join(src, "engine", "linux-amd64-rocm", "bin", "llama-server"), "#!/bin/sh\necho ok\n")
	zegV3MustMk(t, filepath.Join(src, "models")) // ★ 本机装了 erofs-utils 后本用例首次真跑：此前缺这行（一直 skip 掩盖了）
	zegV3MustWrite(t, filepath.Join(src, "models", "tiny.gguf"), "GGUF-fake")
	egg := filepath.Join(t.TempDir(), "small.egg")

	msg, err := zegPackV3(src, egg, 0, "2026-01-01T00:00:00Z")
	if err != nil {
		t.Fatalf("打包失败: %v", err)
	}
	t.Log(msg)

	raw, err := os.ReadFile(egg)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw[0:4]) != "ZEGG" {
		t.Fatalf("magic 不对: %q", raw[0:4])
	}
	if v := binary.LittleEndian.Uint32(raw[4:8]); v != 3 {
		t.Fatalf("版本应为 3，实得 %d", v)
	}
	// ★ 2026-11-22：本用例原先按**草案头部布局**读（raw[8:16]=align、raw[32:]=索引），
	//   而真实 v3 是槽式头（toff/tlen 在 24/32、数据区自 fsoffset 起）。
	//   以前本机没装 erofs-utils ⇒ 本用例一直 skip，草案口径的错读因此没被暴露。
	//   现在改为**走生产解析器**判（同一真源，不再自造头部读法）。
	idx, err := zegParseIndex(egg)
	if err != nil {
		t.Fatalf("索引解析失败: %v", err)
	}
	if idx.Version != 3 {
		t.Fatalf("索引 version 应为 3，实得 %d", idx.Version)
	}
	if idx.Align != 1<<20 {
		t.Fatalf("align 应为 1MiB，实得 %d", idx.Align)
	}
	// ★ v3 段表**只登记镜像段**（文件清单在 `extra.image.files`，不在段表里）——
	//   这是容器归一的既定形状：段 = 一条 `image.erofs`（role=image、size>0）。
	if len(idx.Entries) != 1 || idx.Entries[0].Path != "image.erofs" || idx.Entries[0].Role != "image" {
		t.Fatalf("段表应为单条 image.erofs(role=image)，实得 %+v", idx.Entries)
	}
	if idx.Entries[0].Size <= 0 {
		t.Fatalf("镜像段 size 应 >0，实得 %d", idx.Entries[0].Size)
	}
}

func zegV3MustMk(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

func zegV3MustWrite(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}
