package quota

import (
	"strings"
	"testing"
	"time"
)

func newTestGate(t *testing.T, daily int64) (*Gate, *Store) {
	t.Helper()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	cfg := &Config{
		Timezone: "Asia/Shanghai",
		Tiers:    map[string]TierConfig{"expensive": {Daily: daily}},
		Models:   map[string]string{"m1": "expensive"},
	}
	loc := time.FixedZone("CST", 8*3600)
	// ★ 2026-12-09 修正：`Store.Used` 内部用**真实时钟**判断 hold 是否过期，
	//   若这里注入固定时间（如 2026-12-09 10:00），预占一落就「已过期」⇒ Used 恒 0（假红）。
	//   所以闸门的 Now 必须与 Store 的时钟同源：用真实 time.Now。
	return &Gate{Store: s, Cfg: cfg, Loc: loc, Now: time.Now}, s
}

// 判据 1：空库首条 ⇒ 放行，且预占已落（Used == estimate）
func TestGateAdmitsAndHolds(t *testing.T) {
	g, s := newTestGate(t, 1000)
	r, err := g.Admit(AdmitReq{CallID: "c1", Model: "m1", Machine: "pc01", Window: "daily", Estimate: 600})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Allow {
		t.Fatalf("应放行：%+v", r)
	}
	start, _, _ := WindowStart(g.Now(), WindowDaily, g.Loc)
	if used, _ := s.Used("expensive", start); used != 600 {
		t.Fatalf("预占应已落：Used=%d want 600", used)
	}
}

// 判据 2：第二条撞线 ⇒ 拒，日志 decision=reject
func TestGateRejectsSecond(t *testing.T) {
	g, _ := newTestGate(t, 1000)
	if _, err := g.Admit(AdmitReq{CallID: "c1", Model: "m1", Machine: "pc01", Window: "daily", Estimate: 600}); err != nil {
		t.Fatal(err)
	}
	r, err := g.Admit(AdmitReq{CallID: "c2", Model: "m1", Machine: "pc01", Window: "daily", Estimate: 600})
	if err != nil {
		t.Fatal(err)
	}
	if r.Allow || r.Cause != "limit_exceeded" {
		t.Fatalf("应拒：%+v", r)
	}
	if !strings.Contains(r.Log, "decision=reject") {
		t.Fatalf("日志应带 reject：%s", r.Log)
	}
}

// 判据 3：首轮豁免 ⇒ 放行（即便必然撞线）
func TestGateFirstRoundExempt(t *testing.T) {
	g, _ := newTestGate(t, 100)
	r, err := g.Admit(AdmitReq{CallID: "c1", Model: "m1", Machine: "pc01", Window: "daily", Estimate: 999, FirstRound: true})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Allow || r.Cause != "first_round_exempt" {
		t.Fatalf("首轮应豁免：%+v", r)
	}
	if !strings.Contains(r.Log, "decision=allow") {
		t.Fatalf("日志应带 allow：%s", r.Log)
	}
}
