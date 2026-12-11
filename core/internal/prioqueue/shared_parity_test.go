package prioqueue

// shared_parity_test.go —— 两侧**同口径的对拍**（queue-class）：主控 prioqueue ↔ shared/prio。
//
// 为什么这条测试必须在 core：core 是唯一能同时引用两个 module 的包（agent 只引 shared）。
// 子端那一侧的对拍在 agent/internal/backend/queue_class_test.go（它断言权重取自 shared、
// 不自写一套）。两条一起才叫「两边同口径」，只看一边等于没看。
//
// 红了意味着两件事之一，都等于「同一条队列在两端排两套序」，必须当场修：
//   ① prioqueue 的字面量/权重被改而 shared/prio 没跟（或反过来）；
//   ② 解析的严格面漂了（一端收下、一端拒收 ⇒ 同一份令牌在两端档位不同）。

import (
	"testing"

	"github.com/Mr2109/zerg-swarm/shared/prio"
)

func TestSharedPrioParity(t *testing.T) {
	// ① 权重逐格相等（✗ 不许「看起来差不多」）。
	if WeightInteractive != prio.WeightInteractive ||
		WeightCocoon != prio.WeightCocoon ||
		WeightBatch != prio.WeightBatch {
		t.Fatalf("权重对拍不上：prioqueue %d/%d/%d vs shared/prio %d/%d/%d",
			WeightInteractive, WeightCocoon, WeightBatch,
			prio.WeightInteractive, prio.WeightCocoon, prio.WeightBatch)
	}

	// ② 字面量逐格相等（落盘 / 日志 / HTTP 头共用这三种拼写）。
	for _, p := range []struct {
		c    Class
		want string
	}{
		{ClassInteractive, prio.Interactive.String()},
		{ClassCocoon, prio.Cocoon.String()},
		{ClassBatch, prio.Batch.String()},
	} {
		if got := p.c.String(); got != p.want {
			t.Fatalf("字面量对拍不上：%v 写成 %q，shared/prio 是 %q", p.c, got, p.want)
		}
	}

	// ③ 解析两面逐格同意：同一输入 ⇒ 同一档 + 同一拒 + **同一句文案**。
	for _, in := range []string{"", "interactive", " INTERACTIVE ", "cocoon", " CocoOn ", "batch", "BATCH", "urgent", "inter", "0", "-1", "互动"} {
		got, gerr := ParseClass(in)
		want, werr := prio.Parse(in)
		if (gerr == nil) != (werr == nil) {
			t.Fatalf("ParseClass(%q) 拒收=%v，shared/prio 拒收=%v（严格面漂了）", in, gerr != nil, werr != nil)
		}
		if gerr == nil && got.String() != want.String() {
			t.Fatalf("ParseClass(%q) = %v，shared/prio = %v", in, got, want)
		}
		if gerr != nil && gerr.Error() != werr.Error() {
			t.Fatalf("ParseClass(%q) 文案 = %q，shared/prio = %q（调用方按这句话排障）", in, gerr, werr)
		}
		// 宽松面（存量件 / 老盘数据）也必须同一落点。
		if lo, lw := ClassOrDefault(in), prio.OrDefault(in); lo.String() != lw.String() {
			t.Fatalf("OrDefault(%q) = %v，shared/prio = %v", in, lo, lw)
		}
	}

	// ④ 顺序判据同向：三档两两比较，两边结论一致。
	all := []struct {
		local Class
		sh    prio.Class
	}{
		{ClassInteractive, prio.Interactive},
		{ClassCocoon, prio.Cocoon},
		{ClassBatch, prio.Batch},
	}
	for _, a := range all {
		for _, b := range all {
			localOutranks := a.local.Weight() > b.local.Weight()
			sharedOutranks := a.sh.Outranks(b.sh)
			if localOutranks != sharedOutranks {
				t.Fatalf("顺序判据反向：%v vs %v ⇒ 本地 %v / shared %v", a.local, b.local, localOutranks, sharedOutranks)
			}
		}
	}
}
