package quota

import (
	"testing"
	"time"
)

// 判据：Cfg == nil ⇒ fail-open（不拦任何调用），且不落任何预占。
func TestGateFailOpen(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	loc := time.FixedZone("CST", 8*3600)
	g := &Gate{Store: s, Cfg: nil, Loc: loc, Now: time.Now}

	// 取窗口起点，用于前后比对 Used
	start, _, err := WindowStart(time.Now(), WindowDaily, loc)
	if err != nil {
		t.Fatal(err)
	}
	before, err := s.Used("expensive", start)
	if err != nil {
		t.Fatal(err)
	}

	r, err := g.Admit(AdmitReq{CallID: "c1", Model: "m1", Machine: "pc01", Window: "daily", Estimate: 600})
	if err != nil {
		t.Fatalf("Cfg==nil 应 fail-open，不应报错：%v", err)
	}
	if !r.Allow {
		t.Fatalf("Cfg==nil 应放行：%+v", r)
	}

	after, err := s.Used("expensive", start)
	if err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("fail-open 不应落预占：Used %d → %d", before, after)
	}
}
