package loopcore

import (
	"testing"
	"time"
)

// TestBudgetPriorBeforeAnySample —— 尚无样本时用先验值（RFC 6298 (2.1) 的 initial RTO）。
func TestBudgetPriorBeforeAnySample(t *testing.T) {
	b := newBudgetState(30 * time.Second)
	if b == nil {
		t.Fatal("prior>0 应返回非 nil")
	}
	if got := b.estimate(); got != 30*time.Second {
		t.Errorf("无样本时应返回先验 30s，实际 %v", got)
	}
}

// TestBudgetFirstSample —— 首次测量：SRTT=R, RTTVAR=R/2 ⇒ est = R + 4*(R/2) = 3R。
func TestBudgetFirstSample(t *testing.T) {
	b := newBudgetState(10 * time.Second)
	b.observe(90 * time.Second)
	if b.srtt != 90*time.Second {
		t.Errorf("SRTT 应为 90s，实际 %v", b.srtt)
	}
	if b.rttvar != 45*time.Second {
		t.Errorf("RTTVAR 应为 45s（R/2），实际 %v", b.rttvar)
	}
	// 90 + 4*45 = 270s
	if got := b.estimate(); got != 270*time.Second {
		t.Errorf("est 应为 270s，实际 %v", got)
	}
}

// TestBudgetConverges —— 连续同值样本应收敛到该值附近。
func TestBudgetConverges(t *testing.T) {
	b := newBudgetState(10 * time.Second)
	for i := 0; i < 10; i++ {
		b.observe(60 * time.Second)
	}
	got := b.estimate()
	// RTTVAR 收敛到 0，est 收敛到 60s
	if got < 55*time.Second || got > 75*time.Second {
		t.Errorf("10 次 60s 样本后 est 应≈60s，实际 %v（srtt=%v rttvar=%v）", got, b.srtt, b.rttvar)
	}
}

// TestBudgetSpikeDecays —— 一次异常慢轮不许永久污染估计（这是 SRTT 相对 max 的核心优势）。
func TestBudgetSpikeDecays(t *testing.T) {
	b := newBudgetState(10 * time.Second)
	for i := 0; i < 5; i++ {
		b.observe(60 * time.Second)
	}
	before := b.estimate()

	b.observe(600 * time.Second) // 一次 10 倍的异常慢轮
	afterSpike := b.estimate()
	if afterSpike <= before {
		t.Fatalf("异常慢轮后 est 应上升：spike 前 %v，spike 后 %v", before, afterSpike)
	}

	for i := 0; i < 10; i++ {
		b.observe(60 * time.Second)
	}
	recovered := b.estimate()
	if recovered >= afterSpike {
		t.Errorf("10 轮正常样本后应回落：spike 后 %v，恢复后 %v", afterSpike, recovered)
	}
	// 相比「取历史最大值」（会一直停在 600s+），SRTT 应该已经明显回落
	if recovered > 300*time.Second {
		t.Errorf("恢复后 est 应远低于 spike 值，实际 %v", recovered)
	}
}

// TestBudgetOrderTrap —— ★ 钉死 RFC 6298 (2.3) 的顺序要求：
// RTTVAR 必须用「更新前的 SRTT」算。
//
// 手算（observe(100s) 后 observe(200s)）：
//
//	第一次：SRTT=100s, RTTVAR=50s
//	第二次（正确）：RTTVAR = (50*3 + |100-200|)/4 = 250/4 = 62.5s
//	              SRTT   = (100*7 + 200)/8 = 900/8 = 112.5s
//	第二次（错误，先更 SRTT）：RTTVAR = (50*3 + |112.5-200|)/4 = 237.5/4 = 59.375s
//
// 两者不同 ⇒ 本测能抓住顺序写反。
func TestBudgetOrderTrap(t *testing.T) {
	b := newBudgetState(10 * time.Second)
	b.observe(100 * time.Second)
	b.observe(200 * time.Second)

	const wantRTTVAR = 62500 * time.Millisecond // 62.5s
	const wantSRTT = 112500 * time.Millisecond  // 112.5s

	if b.rttvar != wantRTTVAR {
		t.Errorf("RTTVAR 应为 %v（用更新前的 SRTT 算）；实际 %v。\n"+
			"若得到 59.375s，说明 SRTT 被提前更新了 —— RFC 6298 (2.3) 明确禁止。",
			wantRTTVAR, b.rttvar)
	}
	if b.srtt != wantSRTT {
		t.Errorf("SRTT 应为 %v，实际 %v", wantSRTT, b.srtt)
	}
}

// TestBudgetNilDisabled —— prior<=0 ⇒ nil，所有方法安全。
func TestBudgetNilDisabled(t *testing.T) {
	if b := newBudgetState(0); b != nil {
		t.Error("prior=0 应返回 nil")
	}
	var b *budgetState
	if got := b.estimate(); got != 0 {
		t.Errorf("nil.estimate() 应为 0，实际 %v", got)
	}
	b.observe(10 * time.Second) // 不许 panic
	if b != nil {
		t.Error("nil 不许被 observe 变成非 nil")
	}
}

// TestBudgetEstimateFloorByPrior —— est 不得低于先验值（RFC 6298 (2.4) 的下限保护）。
func TestBudgetEstimateFloorByPrior(t *testing.T) {
	b := newBudgetState(120 * time.Second)
	b.observe(1 * time.Second) // 极快的一轮
	// SRTT=1s, RTTVAR=0.5s ⇒ 1+2 = 3s，但先验是 120s
	if got := b.estimate(); got != 120*time.Second {
		t.Errorf("est 应被先验 120s 托住，实际 %v", got)
	}
}
