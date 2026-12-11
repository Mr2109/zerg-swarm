package quota

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// openTestStore 用临时目录建一个测试 Store。
func openTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "quota.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// 判据1：limit=1000, estimate=600，并发 2 个 goroutine 同时 Reserve
// ⇒ 恰好 1 个 OK，另一个 Cause=="limit_exceeded"（-race 下也须过）。
func TestReserveConcurrentExactlyOneOK(t *testing.T) {
	s := openTestStore(t)
	expires := time.Now().Unix() + 3600

	results := make([]ReserveResult, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = s.Reserve(ReserveReq{
				CallID:       fmt.Sprintf("conc-%d", i),
				Tier:         "standard",
				OwnerPID:     "pid",
				OwnerSession: "sess",
				WindowStart:  0,
				Estimate:     600,
				Limit:        1000,
				ExpiresAt:    expires,
			})
		}(i)
	}
	wg.Wait()

	okCount := 0
	for i := range results {
		if errs[i] != nil {
			t.Fatalf("Reserve[%d] 出错: %v", i, errs[i])
		}
		if results[i].OK {
			okCount++
		}
	}
	if okCount != 1 {
		t.Fatalf("应恰好 1 个 OK，实际 %d（results=%+v）", okCount, results)
	}
	for i, r := range results {
		if !r.OK && r.Cause != "limit_exceeded" {
			t.Fatalf("results[%d] 非 OK 但 Cause=%q，应为 limit_exceeded", i, r.Cause)
		}
	}
}

// 判据2：limit=0 ⇒ 恒 OK（插 hold 成功，不做上限判定）。
func TestReserveLimitZeroAlwaysOK(t *testing.T) {
	s := openTestStore(t)
	expires := time.Now().Unix() + 3600
	for i := 0; i < 3; i++ {
		res, err := s.Reserve(ReserveReq{
			CallID:       fmt.Sprintf("unlim-%d", i),
			Tier:         "standard",
			OwnerPID:     "pid",
			OwnerSession: "sess",
			WindowStart:  0,
			Estimate:     1 << 40,
			Limit:        0,
			ExpiresAt:    expires,
		})
		if err != nil {
			t.Fatalf("Reserve[%d] 出错: %v", i, err)
		}
		if !res.OK {
			t.Fatalf("Limit==0 应恒 OK，实际 %+v", res)
		}
	}
}

// 判据3：连续两次 Reserve（estimate=600, limit=1000, 串行）
// ⇒ 第一次 OK、第二次不 OK（已用 600+600 > 1000）。
func TestReserveSerialSecondExceeds(t *testing.T) {
	s := openTestStore(t)
	expires := time.Now().Unix() + 3600
	mk := func(callID string) ReserveReq {
		return ReserveReq{
			CallID:       callID,
			Tier:         "standard",
			OwnerPID:     "pid",
			OwnerSession: "sess",
			WindowStart:  0,
			Estimate:     600,
			Limit:        1000,
			ExpiresAt:    expires,
		}
	}

	r1, err := s.Reserve(mk("serial-1"))
	if err != nil {
		t.Fatalf("第一次 Reserve 出错: %v", err)
	}
	if !r1.OK {
		t.Fatalf("第一次应 OK，实际 %+v", r1)
	}

	r2, err := s.Reserve(mk("serial-2"))
	if err != nil {
		t.Fatalf("第二次 Reserve 出错: %v", err)
	}
	if r2.OK {
		t.Fatalf("第二次不应 OK（600+600>1000），实际 %+v", r2)
	}
	if r2.Cause != "limit_exceeded" {
		t.Fatalf("第二次 Cause 应为 limit_exceeded，实际 %q", r2.Cause)
	}
}
