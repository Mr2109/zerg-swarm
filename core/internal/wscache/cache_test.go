package wscache

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// writeFile 写入 path 并返回写入的字节数。
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestHitAvoidsLoad(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	writeFile(t, p, "hello")

	c := New()
	loads := 0
	load := func() ([]byte, error) {
		loads++
		return os.ReadFile(p)
	}

	for i := 0; i < 3; i++ {
		_, hit, err := c.Get(p, load)
		if err != nil {
			t.Fatalf("Get #%d: %v", i, err)
		}
		if i == 0 {
			if hit {
				t.Fatalf("第1次应为 miss")
			}
		} else {
			if !hit {
				t.Fatalf("第%d次应为 hit", i+1)
			}
		}
	}

	if loads != 1 {
		t.Fatalf("load 应只调用 1 次，实际 %d 次", loads)
	}
	hits, misses := c.Stats()
	if hits != 2 || misses != 1 {
		t.Fatalf("Stats 期望 hits=2 misses=1，实际 hits=%d misses=%d", hits, misses)
	}
}

func TestInvalidateOnMtimeChange(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	writeFile(t, p, "v1")

	c := New()
	loads := 0
	load := func() ([]byte, error) {
		loads++
		return os.ReadFile(p)
	}

	// 第一次取：miss，缓存 v1。
	got, hit, err := c.Get(p, load)
	if err != nil {
		t.Fatalf("first Get: %v", err)
	}
	if hit || string(got) != "v1" {
		t.Fatalf("首次应 miss 且内容为 v1，实际 hit=%v content=%q", hit, got)
	}

	// 改写内容（mtime/size 变）。
	writeFile(t, p, "v2-newer")

	// 第二次取：应因失效重新 load，拿到新值，misses=2。
	got2, hit2, err := c.Get(p, load)
	if err != nil {
		t.Fatalf("second Get: %v", err)
	}
	if hit2 {
		t.Fatalf("内容变化后应 miss")
	}
	if string(got2) != "v2-newer" {
		t.Fatalf("应拿到新值，实际 %q", got2)
	}
	if loads != 2 {
		t.Fatalf("load 应被调用 2 次，实际 %d 次", loads)
	}
	if _, misses := c.Stats(); misses != 2 {
		t.Fatalf("misses 应为 2，实际 %d", misses)
	}
}

func TestManualInvalidate(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	writeFile(t, p, "hello")

	c := New()
	load := func() ([]byte, error) { return os.ReadFile(p) }

	if _, hit, _ := c.Get(p, load); hit {
		t.Fatalf("首次应为 miss")
	}
	// 第二次本应命中，但先手动失效。
	c.Invalidate(p)
	if _, hit, _ := c.Get(p, load); hit {
		t.Fatalf("Invalidate 后必 miss")
	}
}

func TestCallerMutationDoesNotPollute(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	writeFile(t, p, "hello")

	c := New()
	load := func() ([]byte, error) { return os.ReadFile(p) }

	got, hit, err := c.Get(p, load)
	if err != nil {
		t.Fatalf("first Get: %v", err)
	}
	if hit {
		t.Fatalf("首次应为 miss")
	}

	// 调用方改动第一次返回的切片第一个字节。
	got[0] = 'X'

	// 再取一次，走命中路径，内容应仍是原值。
	got2, hit2, err := c.Get(p, load)
	if err != nil {
		t.Fatalf("second Get: %v", err)
	}
	if !hit2 {
		t.Fatalf("第二次应命中")
	}
	if string(got2) != "hello" {
		t.Fatalf("缓存不应被调用方改动污染，实际 %q", got2)
	}
}

func TestConcurrentGet(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	writeFile(t, p, "concurrent")

	c := New()
	load := func() ([]byte, error) { return os.ReadFile(p) }

	const goroutines = 8
	const perG = 50

	var wg sync.WaitGroup
	wg.Add(goroutines)
	for g := 0; g < goroutines; g++ {
		go func() {
			defer wg.Done()
			for i := 0; i < perG; i++ {
				if _, _, err := c.Get(p, load); err != nil {
					t.Errorf("Get: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()

	hits, misses := c.Stats()
	total := hits + misses
	if total != goroutines*perG {
		t.Fatalf("hits+misses 应为 %d，实际 %d", goroutines*perG, total)
	}
}
