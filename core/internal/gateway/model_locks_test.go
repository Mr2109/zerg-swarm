package gateway

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeLockFile(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "model_locks.json")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLockAllows(t *testing.T) {
	p := writeLockFile(t, `{"id":"model-locks.v1","locks":[{"machine":"Mr2109","model":"qwen4-35b"}]}`)
	if !lockAllowsAt(p, "qwen4-35b", "Mr2109") {
		t.Fatal("锁机接锁定模型应放行")
	}
	if lockAllowsAt(p, "qwen38-strata-iq2xs", "Mr2109") {
		t.Fatal("锁机接别的模型必须拒绝")
	}
	if !lockAllowsAt(p, "qwen38-strata-iq2xs", "pc01") {
		t.Fatal("未锁机应放行")
	}
}

func TestLockExpiredAllows(t *testing.T) {
	past := time.Now().Add(-time.Minute).Format(time.RFC3339)
	p := writeLockFile(t, `{"id":"model-locks.v1","locks":[{"machine":"Mr2109","model":"qwen4-35b","expires_at":"`+past+`"}]}`)
	if !lockAllowsAt(p, "qwen38-strata-iq2xs", "Mr2109") {
		t.Fatal("过期锁不应再拦别的模型")
	}
}

func TestLockBadFileIgnored(t *testing.T) {
	p := writeLockFile(t, `{not-json`)
	if !lockAllowsAt(p, "qwen38-strata-iq2xs", "Mr2109") {
		t.Fatal("坏件必须忽略锁（保全局可用）")
	}
}

func TestLockCacheEviction(t *testing.T) {
	lockCacheMu.Lock()
	lockCache = map[string]*lockCacheEntry{}
	lockCacheMu.Unlock()

	dir := t.TempDir()
	var paths []string
	for i := 0; i < 10; i++ {
		p := filepath.Join(dir, fmt.Sprintf("lock_%d.json", i))
		if err := os.WriteFile(p, []byte(`{"id":"model-locks.v1","locks":[]}`), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, time.Now().Add(time.Duration(i)*time.Second), time.Now().Add(time.Duration(i)*time.Second))
		paths = append(paths, p)
		lockTableAt(p)
	}

	lockCacheMu.Lock()
	defer lockCacheMu.Unlock()
	if len(lockCache) > 8 {
		t.Fatalf("lockCache should <= 8, got %d", len(lockCache))
	}
	if _, ok := lockCache[paths[9]]; !ok {
		t.Fatal("most recently written path should still be in cache")
	}
}

func TestLockHotReload(t *testing.T) {
	p := writeLockFile(t, `{"id":"model-locks.v1","locks":[]}`)
	if !lockAllowsAt(p, "qwen38-strata-iq2xs", "Mr2109") {
		t.Fatal("无锁应放行")
	}
	// 改成锁 Mr2109→qwen4，同进程不重启应立刻生效
	if err := os.WriteFile(p, []byte(`{"id":"model-locks.v1","locks":[{"machine":"Mr2109","model":"qwen4-35b"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	if lockAllowsAt(p, "qwen38-strata-iq2xs", "Mr2109") {
		t.Fatal("热读必须立刻生效")
	}
}
