// queue_class_test.go —— 子端队列的档位序判据（queue-class 的验收：三种 class 各发 N 条
// ⇒ 完成顺序符合 interactive > cocoon > batch）。
//
// 为什么在 backend 层验：worker 是串行消费（inferLoop 一次取一件 ⇒ **出队序 = 完成序**），
// 所以「完成顺序」这一条能在纯队列层被逐条钉死，不必起真引擎。

package backend

import (
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/shared/prio"
)

// 三档各 N 条、**最坏交错**（低档先灌满）⇒ 出队序必须是 全部 interactive → 全部 cocoon →
// 全部 batch；同档内按入队先后（不许因为选档打乱 FIFO）。
func TestWaitQueue_ClassThreeTierOrder(t *testing.T) {
	const n = 5
	m := &Manager{}
	var want []string
	// 先 batch（最低档先到、等得最久），再 cocoon，最后 interactive —— 老化的极端形态。
	for _, tier := range []struct {
		class prio.Class
		label string
	}{
		{prio.Batch, "b"},
		{prio.Cocoon, "c"},
		{prio.Interactive, "i"},
	} {
		for i := 0; i < n; i++ {
			p := tier.label + string(rune('0'+i))
			if !m.WaitQPushClass("m", p, 0, tier.class) {
				t.Fatalf("入队失败：%s", p)
			}
		}
	}
	for _, tier := range []struct{ label string }{{"i"}, {"c"}, {"b"}} {
		for i := 0; i < n; i++ {
			want = append(want, tier.label+string(rune('0'+i)))
		}
	}

	// 观测面也必须是**服务序**（队头 ETA 才有意义）。
	var peeked []string
	for _, it := range m.WaitQPeek() {
		peeked = append(peeked, it.Class) // WaitItem.Class 是 string（观测面直出）
	}
	wantTiers := []string{prio.Interactive.String(), prio.Interactive.String(), prio.Interactive.String(), prio.Interactive.String(), prio.Interactive.String(),
		prio.Cocoon.String(), prio.Cocoon.String(), prio.Cocoon.String(), prio.Cocoon.String(), prio.Cocoon.String(),
		prio.Batch.String(), prio.Batch.String(), prio.Batch.String(), prio.Batch.String(), prio.Batch.String()}
	for i := range wantTiers {
		if peeked[i] != wantTiers[i] {
			t.Fatalf("peek 第 %d 项 = %s，want %s（peek 必须是服务序）", i, peeked[i], wantTiers[i])
		}
	}

	var got []string
	for {
		_, payload, ok, mismatch := m.WaitQPop(func() string { return "m" }, false)
		if mismatch {
			t.Fatal("当前卵与入队模型一致，不该 mismatch")
		}
		if !ok {
			break
		}
		got = append(got, payload.(string))
	}
	if len(got) != len(want) {
		t.Fatalf("出队 %d 件，want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("出队序 = %v，want %v", got, want)
		}
	}
}

// 空 class（老调用方 / 零值结构体）⇒ cocoon；同档内按 seq FIFO。
func TestWaitQueue_EmptyClassIsCocoonAndFIFO(t *testing.T) {
	if got := prio.Class("").String(); got != prio.Cocoon.String() {
		t.Fatalf("空 class 应为 cocoon，实得 %s", got)
	}
	m := &Manager{}
	if !m.WaitQPush("m", "old-caller", 0) { // 旧签名：不带 class
		t.Fatal("入队失败")
	}
	if !m.WaitQPushClass("m", "cocoon-1", 0, prio.Cocoon) {
		t.Fatal("入队失败")
	}
	items := m.WaitQPeek()
	if len(items) != 2 || items[0].Class != prio.Cocoon.String() || items[1].Class != prio.Cocoon.String() {
		t.Fatalf("peek = %+v，want 两件 cocoon", items)
	}
	for i, want := range []string{"old-caller", "cocoon-1"} {
		_, payload, ok, _ := m.WaitQPop(func() string { return "m" }, false)
		if !ok || payload.(string) != want {
			t.Fatalf("第 %d 件 = %v，want %s（同档必须 FIFO）", i, payload, want)
		}
	}
}

// 出队重校验挑的是**服务序第 0 名**（不是切片第 0 位）：batch 挡在前面时，
// 交互件仍先被看见（mismatch 也回报它），且摘除兜底摘的就是这一件 —— 否则摘错件。
func TestWaitQueue_ClassSelectionBeatsSlotOrder(t *testing.T) {
	m := &Manager{}
	if !m.WaitQPushClass("batch-model", "b-low", 40*time.Second, prio.Batch) {
		t.Fatal("入队失败")
	}
	if !m.WaitQPushClass("other", "i-high", time.Second, prio.Interactive) {
		t.Fatal("入队失败")
	}
	// 当前卵是 batch-model：交互件在服务序最前，但它要的不是当前卵 ⇒ mismatch 且不摘除。
	item, payload, ok, mismatch := m.WaitQPop(func() string { return "batch-model" }, false)
	if ok || !mismatch {
		t.Fatalf("ok=%v mismatch=%v，want 未摘除的 mismatch", ok, mismatch)
	}
	if item.Model != "other" || item.Class != prio.Interactive.String() || payload != "i-high" {
		t.Fatalf("mismatch 应回报服务序第 0 名（交互件），实得 %+v / %v", item, payload)
	}
	if m.WaitQLen() != 2 {
		t.Fatalf("mismatch 不得摘除，实得长度 %d", m.WaitQLen())
	}
	// 兜底摘除必须摘**同一件**（交互件），否则低档件被误杀且交互件永远卡在队首。
	if it, p, ok := m.WaitQDropHead(); !ok || p != "i-high" || it.Class != prio.Interactive.String() {
		t.Fatalf("dropHead 摘到 %+v / %v，want 交互件（服务序第 0 名）", it, p)
	}
	if items := m.WaitQPeek(); len(items) != 1 || items[0].Class != prio.Batch.String() {
		t.Fatalf("摘除后应只剩 batch 件，实得 %+v", items)
	}
	// 队头 ETA 也按服务序（交互件已走 ⇒ 剩下 batch 的 40 s）。
	if eta, ok := m.WaitQHeadETA(); !ok || eta != 40 {
		t.Fatalf("队头 ETA = %v ok=%v，want 40", eta, ok)
	}
}

// 权重口径与主控同源：子端只认 shared/prio 的数值，不许自写一套。
func TestWaitQueue_ClassWeightsComeFromShared(t *testing.T) {
	if prio.WeightInteractive != 200 || prio.WeightCocoon != 120 || prio.WeightBatch != 60 {
		t.Fatalf("权重口径漂了：%d/%d/%d", prio.WeightInteractive, prio.WeightCocoon, prio.WeightBatch)
	}
}
