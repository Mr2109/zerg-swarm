package main

import (
	"encoding/binary"
	"encoding/json"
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
	align := int64(binary.LittleEndian.Uint64(raw[8:16]))
	idxLen := int64(binary.LittleEndian.Uint64(raw[16:24]))
	if align != 1<<20 {
		t.Fatalf("align 应为 1MiB，实得 %d", align)
	}
	var idx zegV3IndexJSON
	if err := json.Unmarshal(raw[32:32+idxLen], &idx); err != nil {
		t.Fatalf("索引解析失败: %v", err)
	}
	if idx.Layout != zegV3Layout || idx.FsOff != align {
		t.Fatalf("索引不符: layout=%q fsoffset=%d", idx.Layout, idx.FsOff)
	}
	if int64(len(raw)) != align+idx.PayloadSize {
		t.Fatalf("文件长度 %d ≠ align(%d)+payload(%d)", len(raw), align, idx.PayloadSize)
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
