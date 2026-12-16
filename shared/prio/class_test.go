package prio

// class_test.go —— 三档口径的判据（主控 prioqueue 与子端队列共用同一份）。
//
// 覆盖：解析的严格/宽松两面、权重顺序、以及「最小档差 ＞ 老化封顶+粘性」这条
// 让低档在算术上追不上高档的不等式（数值改坏了这里先红，而不是线上才发现）。

import "testing"

func TestParseStrictAndLenient(t *testing.T) {
	cases := []struct {
		in   string
		want Class
	}{
		{"", Cocoon}, {string(Cocoon), Cocoon}, {"  COCOON  ", Cocoon},
		{"interactive", Interactive}, {" Interactive ", Interactive},
		{"batch", Batch}, {"BATCH", Batch},
	}
	for _, c := range cases {
		got, err := Parse(c.in)
		if err != nil || got != c.want {
			t.Fatalf("Parse(%q) = (%v,%v)，want %v", c.in, got, err, c.want)
		}
		if OrDefault(c.in) != c.want {
			t.Fatalf("OrDefault(%q) = %v，want %v", c.in, OrDefault(c.in), c.want)
		}
	}
	// 未知字面量：严格面必须拒（✗ 静默降档），宽松面落 cocoon。
	if _, err := Parse("urgent"); err == nil {
		t.Fatal("Parse 未知 class 必须报错")
	}
	if got := OrDefault("urgent"); got != Cocoon {
		t.Fatalf("OrDefault 未知 class 应落 cocoon，实得 %v", got)
	}
}

func TestWeightsOrderAndMinGap(t *testing.T) {
	if !(Interactive.Weight() > Cocoon.Weight() && Cocoon.Weight() > Batch.Weight()) {
		t.Fatalf("权重顺序坏了：%d / %d / %d", Interactive.Weight(), Cocoon.Weight(), Batch.Weight())
	}
	if got := Class("不认识").Weight(); got != WeightCocoon {
		t.Fatalf("未知 class 的权重应为 cocoon，实得 %d", got)
	}
	// 判据①：最小档差 ＞ 老化封顶 + 粘性加分（本包不引用那两个量，用常量断言防手滑）。
	const agingCap, affinityBonus = 50, 8
	if minGap := Cocoon.Weight() - Batch.Weight(); minGap <= agingCap+affinityBonus {
		t.Fatalf("最小档差 %d 不大于 老化封顶+粘性 %d ⇒ 老化的 batch 会追上 cocoon", minGap, agingCap+affinityBonus)
	}
	if !Interactive.Outranks(Cocoon) || Cocoon.Outranks(Interactive) {
		t.Fatal("Outranks 方向错")
	}
}
