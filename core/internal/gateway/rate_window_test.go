package gateway

import (
	"sync"
	"testing"
	"time"
)

func TestRateWindowAddSample(t *testing.T) {
	w := &RateWindow{}
	w.Add("Mr2109", 100, time.Second)
	w.Add("Mr2109", 200, 2*time.Second)
	got, ok := w.Sample("Mr2109", 5*time.Minute)
	if !ok {
		t.Fatal("应有样本")
	}
	if got < 99.9 || got > 100.1 {
		t.Fatalf("速率 = %.2f，要 100", got)
	}
}

func TestRateWindowExpiredBucketsIgnored(t *testing.T) {
	w := &RateWindow{}
	w.Add("pc02", 100, time.Second)
	// 手工塞一个 1 小时前的桶到「非当前桶」的位置（避免下标撞掉新样本）
	now := time.Now().Unix()
	old := now - 3600
	old -= old % rateBucketSec
	curIdx := int((now / rateBucketSec) % rateBucketCount)
	oldIdx := (curIdx + 1) % rateBucketCount
	w.mu.Lock()
	h := w.hosts["pc02"]
	h.buckets[oldIdx] = rateBucket{Start: old, Tokens: 9999, Nanos: int64(time.Second)}
	w.mu.Unlock()

	got, ok := w.Sample("pc02", time.Minute)
	if !ok {
		t.Fatal("应有样本")
	}
	if got < 99.9 || got > 100.1 {
		t.Fatalf("过期桶不应计入：速率 = %.2f，要 100", got)
	}
}

func TestRateWindowNoSample(t *testing.T) {
	w := &RateWindow{}
	if _, ok := w.Sample("nope", time.Minute); ok {
		t.Fatal("无样本必须 ok=false")
	}
	w.Add("x", 0, time.Second)
	if _, ok := w.Sample("x", time.Minute); ok {
		t.Fatal("tokens=0 不应产生样本")
	}
}

func TestRateWindowConcurrent(t *testing.T) {
	w := &RateWindow{}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := 0; k < 100; k++ {
				w.Add("Mr2109", 10, 100*time.Millisecond)
				_, _ = w.Sample("Mr2109", time.Minute)
			}
		}()
	}
	wg.Wait()
	if _, ok := w.Sample("Mr2109", 5*time.Minute); !ok {
		t.Fatal("并发后应仍有样本")
	}
}
