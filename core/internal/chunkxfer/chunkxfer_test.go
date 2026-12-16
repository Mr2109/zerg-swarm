package chunkxfer

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func sha256HexFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// TestChunkxferCopyRoundtrip：小件 / 多块件 / 空文件 三格，内容与整件 sha 一致。
func TestChunkxferCopyRoundtrip(t *testing.T) {
	dir := t.TempDir()

	cases := []struct {
		name string
		data []byte
	}{
		{"small", []byte("hello world")},
		{"multi", make([]byte, 1024*1024)}, // 1 MiB，远超 32 MiB 默认块
		{"empty", []byte{}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := filepath.Join(dir, "src")
			dst := filepath.Join(dir, "dst")
			if err := os.WriteFile(src, c.data, 0o644); err != nil {
				t.Fatalf("write src: %v", err)
			}
			// 多块件填随机内容（make 返回全零）
			if c.name == "multi" {
				if err := os.WriteFile(src, makeRandomBytes(t, len(c.data)), 0o644); err != nil {
					t.Fatalf("fill multi: %v", err)
				}
			}

			res, err := Copy(src, dst, Options{})
			if err != nil {
				t.Fatalf("copy: %v", err)
			}
			if res.Bytes != int64(len(c.data)) {
				t.Fatalf("Bytes = %d, want %d", res.Bytes, len(c.data))
			}
			if got, want := sha256HexFile(t, dst), sha256HexFile(t, src); got != want {
				t.Fatalf("整件 sha 不符: got %s want %s", got, want)
			}
			// 空文件：Chunks=0，SHA256=空串 sha256
			if c.name == "empty" {
				if res.Chunks != 0 {
					t.Fatalf("空文件 Chunks = %d, want 0", res.Chunks)
				}
				if res.SHA256 != sha256Hex([]byte("")) {
					t.Fatalf("空文件 SHA256 = %q, 应为空串 sha256", res.SHA256)
				}
			}
		})
	}
}

// TestChunkxferChunkCount：1MiB 文件 + ChunkSize 256KiB ⇒ Chunks=4。
func TestChunkxferChunkCount(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	const total = 1024 * 1024
	if err := os.WriteFile(src, make([]byte, total), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	res, err := Copy(src, dst, Options{ChunkSize: 256 * 1024})
	if err != nil {
		t.Fatalf("copy: %v", err)
	}
	if res.Chunks != 4 {
		t.Fatalf("Chunks = %d, want 4", res.Chunks)
	}
}

func makeRandomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rand: %v", err)
	}
	return b
}
