package quota

import (
	"testing"
	"time"
)

func TestGateRelaxPath(t *testing.T) {
	// 1. 建 Store + Config + Gate
	store, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	cfg := &Config{
		Tiers:  map[string]TierConfig{"expensive": {Daily: 1000}},
		Models: map[string]string{"m1": "expensive"},
	}
	gate := &Gate{
		Store: store,
		Cfg:   cfg,
		Loc:   time.FixedZone("CST", 8*3600),
		Now:   time.Now,
	}

	// 2. 加 relax，然后 Admit — 应 Allow，Limit 被覆盖为 5000
	if err := gate.Store.AddRelax("m1", "daily", 5000, 3600, "实测放宽", "test"); err != nil {
		t.Fatalf("AddRelax: %v", err)
	}
	res, err := gate.Admit(AdmitReq{
		CallID:    "call-1",
		Model:     "m1",
		Machine:   "test",
		TaskID:    "task-1",
		SessionID: "sess-1",
		Tier:      "expensive",
		Window:    "daily",
		Estimate:  3000,
		// ★ 2026-12-09 修正：这里**不能**带 FirstRound —— 首轮豁免分支直接返回原始上限，
		//   本用例要验的是 relax 覆盖，两者混在一起只会验到豁免。
	})
	if err != nil {
		t.Fatalf("Admit(relax): %v", err)
	}
	if !res.Allow {
		t.Fatalf("断言1: 期望 Allow=true, 实际 Allow=false, Cause=%q", res.Cause)
	}
	if res.Limit != 5000 {
		t.Fatalf("断言2: 期望 Limit=5000, 实际 Limit=%d", res.Limit)
	}

	// 3. 反面对照：新 Store 无 relax，同一请求应 Allow=false, Cause=="limit_exceeded"
	store2, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open(store2): %v", err)
	}
	gate2 := &Gate{
		Store: store2,
		Cfg:   cfg,
		Loc:   time.FixedZone("CST", 8*3600),
		Now:   time.Now,
	}
	res2, err := gate2.Admit(AdmitReq{
		CallID:    "call-2",
		Model:     "m1",
		Machine:   "test",
		TaskID:    "task-2",
		SessionID: "sess-2",
		Tier:      "expensive",
		Window:    "daily",
		Estimate:  3000,
		// ★ 2026-12-09 修正：这里**不能**带 FirstRound —— 首轮豁免分支直接返回原始上限，
		//   本用例要验的是 relax 覆盖，两者混在一起只会验到豁免。
	})
	if err != nil {
		t.Fatalf("Admit(no-relax): %v", err)
	}
	if res2.Allow {
		t.Fatalf("断言3: 期望 Allow=false, 实际 Allow=true")
	}
	if res2.Cause != "limit_exceeded" {
		t.Fatalf("断言3: 期望 Cause=limit_exceeded, 实际 Cause=%q", res2.Cause)
	}
}
