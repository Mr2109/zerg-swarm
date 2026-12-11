package quota

import (
	"sync"
	"testing"
	"time"
)

// TestGateConcurrentNoOverIssue 钉死「闸门并发不超发」（验收第 4 条在 Gate 层的回归）：
// 两个 goroutine 同时 Admit 各 600，daily 限额 1000，
// 恰好 1 个 Allow，另一个被拒且 Cause==limit_exceeded，事后 Used 恰为 600。
func TestGateConcurrentNoOverIssue(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)

	st, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:): %v", err)
	}
	defer st.Close()

	cfg := &Config{
		Timezone: "Asia/Shanghai",
		Tiers:    map[string]TierConfig{"expensive": {Daily: 1000}},
		Models:   map[string]string{"m1": "expensive"},
	}
	g := &Gate{Store: st, Cfg: cfg, Loc: loc, Now: time.Now}

	type admitOutcome struct {
		res AdmitResult
		err error
	}
	outcomes := make(chan admitOutcome, 2)

	var wg sync.WaitGroup
	wg.Add(2)
	for _, callID := range []string{"c1", "c2"} {
		go func(id string) {
			defer wg.Done()
			res, err := g.Admit(AdmitReq{
				CallID:   id,
				Model:    "m1",
				Tier:     "expensive",
				Window:   "daily",
				Estimate: 600,
			})
			outcomes <- admitOutcome{res: res, err: err}
		}(callID)
	}
	wg.Wait()
	close(outcomes)

	allowCount := 0
	denySeen := false
	denyCause := ""
	for o := range outcomes {
		if o.err != nil {
			t.Fatalf("Admit returned error: %v", o.err)
		}
		if o.res.Allow {
			allowCount++
		} else {
			denySeen = true
			denyCause = o.res.Cause
		}
	}

	// 断言 2：Allow==true 的恰好 1 个
	if allowCount != 1 {
		t.Fatalf("expected exactly 1 allowed Admit, got %d", allowCount)
	}

	// 断言 3：被拒那条 Cause == "limit_exceeded"
	if !denySeen {
		t.Fatal("expected one denied Admit, got none")
	}
	if denyCause != "limit_exceeded" {
		t.Fatalf("denied Cause = %q, want %q", denyCause, "limit_exceeded")
	}

	// 断言 4：事后 Used 恰为 600（不是 1200）
	start, _, err := WindowStart(time.Now(), WindowDaily, loc)
	if err != nil {
		t.Fatalf("WindowStart: %v", err)
	}
	used, err := st.Used("expensive", start)
	if err != nil {
		t.Fatalf("Used: %v", err)
	}
	if used != 600 {
		t.Fatalf("Used = %d, want 600", used)
	}
}
