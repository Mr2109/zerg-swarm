package prioqueue

// queue_aging_env_test.go —— queue-aging（30 s 可关）/ 同 slice 保留位 / 解释面 的判据。
//
// 四组（任务单 ①②③④）：
//  ① 等满 31 s 的件分数**严格高于**同类新件，且 Pick 真的选它；
//  ② `ZERG_QUEUE_AGING_S=0` ⇒ 老化项恒 0（逐字回到「只看档位 + 入队先后」）；
//  ③ 同 slice 在跑已满 N ⇒ 第 N+1 件**不进本轮候选**（不前插），其余片照常；
//  ④ Decide/Explain 能逐项说明「为何这个先跑」（基础/老化/粘性/排名 + 保留位说明）。
//
// 只跑本件：
//
//	cd core && go test ./internal/prioqueue/ -run '^TestQueue' -count=1
import (
	"math"
	"strings"
	"testing"
	"time"
)

func knobsFrom(pairs map[string]string) func(string) string {
	return func(k string) string { return pairs[k] }
}

// ── ① 30 s 一格：等 31 s 的件优先级高于同类新件 ─────────────────────

func TestQueueAgingPromotes31sWaiter(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	p := New(DefaultConfig())

	fresh := Item{Key: "fresh", Class: ClassBatch, Enqueued: now}
	wait29 := Item{Key: "wait29", Class: ClassBatch, Enqueued: now.Add(-29 * time.Second)}
	wait31 := Item{Key: "wait31", Class: ClassBatch, Enqueued: now.Add(-31 * time.Second)}

	if got := p.AgingScore(29 * time.Second); got != 0 {
		t.Fatalf("29 s 未满一格却拿了老化分 %d", got)
	}
	if got, want := p.AgingScore(31*time.Second), AgingStepDefault; got != want {
		t.Fatalf("31 s 老化分 = %d，want %d（恰好一格）", got, want)
	}
	if got, want := p.AgingScore(time.Hour), AgingCapDefault; got != want {
		t.Fatalf("老化没封顶：1 h = %d，want %d（封顶后低档才追不上高档）", got, want)
	}
	if got, want := p.Score(wait31, "", now, nil), p.Score(fresh, "", now, nil)+AgingStepDefault; got != want {
		t.Fatalf("31 s 老件分数 %d，want 新件 %d + %d", got, want, AgingStepDefault)
	}

	idx, reason, ok := p.Pick([]Item{fresh, wait29, wait31}, "", now, nil)
	if !ok || idx != 2 || reason != ReasonScore {
		t.Fatalf("Pick = (%d,%q,%v)，want (2,score,true) —— 等 31 s 的那件必须先跑", idx, reason, ok)
	}
}

// ── ② aging=0 ⇒ 关闭：逐字回到「档位 + 入队先后」 ────────────────────

func TestQueueAgingZeroDisablesAging(t *testing.T) {
	k := ParseQueueKnobs(knobsFrom(map[string]string{EnvQueueAgingSeconds: "0"}))
	if k.AgingSeconds != 0 {
		t.Fatalf("ZERG_QUEUE_AGING_S=0 解析成 %d，want 0（0 是**关闭**，不是缺省 30）", k.AgingSeconds)
	}
	if len(k.Warnings) != 0 {
		t.Fatalf("0 是合法值，不该有告警：%v", k.Warnings)
	}
	c := k.Config()
	if c.AgingStep >= 0 || c.AgingCap >= 0 {
		t.Fatalf("关闭态没落到负值（normalized 会拿 0 补缺省）：step=%d cap=%d", c.AgingStep, c.AgingCap)
	}
	if err := c.Check(); err != nil {
		t.Fatalf("关闭老化后配置自检不过：%v", err)
	}

	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	p := New(c)
	for _, w := range []time.Duration{0, time.Second, 29 * time.Second, 31 * time.Second, time.Hour, 1000 * time.Hour} {
		if got := p.AgingScore(w); got != 0 {
			t.Fatalf("aging=0 时等 %v 仍拿了 %d 分（没真关）", w, got)
		}
	}

	old := Item{Key: "old", Class: ClassCocoon, Enqueued: now.Add(-time.Hour)}
	fresh := Item{Key: "fresh", Class: ClassCocoon, Enqueued: now}
	if got := p.Score(old, "", now, nil); got != WeightCocoon {
		t.Fatalf("关闭后老件得分 = %d，want 纯档位权重 %d", got, WeightCocoon)
	}
	if got := p.Score(fresh, "", now, nil); got != WeightCocoon {
		t.Fatalf("关闭后新件得分 = %d，want %d", got, WeightCocoon)
	}
	// 同分 ⇒ 先入队者先（引入老化之前的次序）。
	if idx, reason, ok := p.Pick([]Item{fresh, old}, "", now, nil); !ok || idx != 1 || reason != ReasonScore {
		t.Fatalf("关闭老化后 Pick = (%d,%q,%v)，want (1,score)（先入队者先）", idx, reason, ok)
	}
	// 跨档也不翻：batch 等 10 h 也只有档位权重 60，新的 cocoon 120 照旧赢。
	ancientBatch := Item{Key: "batch-ancient", Class: ClassBatch, Enqueued: now.Add(-10 * time.Hour)}
	if got := p.Score(ancientBatch, "", now, nil); got != WeightBatch {
		t.Fatalf("关闭后 batch 老件得分 = %d，want %d", got, WeightBatch)
	}
	if idx, _, _ := p.Pick([]Item{ancientBatch, fresh}, "", now, nil); idx != 1 {
		t.Fatalf("关闭老化后 batch 翻到了 cocoon 前面（idx=%d）", idx)
	}
}

func TestQueueKnobsParse(t *testing.T) {
	k := ParseQueueKnobs(nil)
	if k.AgingSeconds != int(AgingUnitDefault/time.Second) || k.ReserveN != ReserveNDefault {
		t.Fatalf("缺省 = aging %ds / N %d，want 30 / 4", k.AgingSeconds, k.ReserveN)
	}
	// 非法值不许静默关机：回缺省 + 一条告警。
	k = ParseQueueKnobs(knobsFrom(map[string]string{EnvQueueAgingSeconds: "abc", EnvQueueReserveN: "2"}))
	if k.AgingSeconds != 30 || k.ReserveN != 2 {
		t.Fatalf("非法 aging 回落到 %d / N=%d，want 30 / 2", k.AgingSeconds, k.ReserveN)
	}
	if len(k.Warnings) != 1 || !strings.Contains(k.Warnings[0], EnvQueueAgingSeconds) {
		t.Fatalf("非法值没留痕：%v", k.Warnings)
	}
	// N=0 ⇒ 保留位关闭（三闸恒 false，账照记）。
	c := ParseQueueKnobs(knobsFrom(map[string]string{EnvQueueReserveN: "0"})).Config()
	if !c.ReserveOff || c.ReserveN != 1 {
		t.Fatalf("N=0 配置 = off:%v N:%d，want off:true N:1（1 只为账本除法安全）", c.ReserveOff, c.ReserveN)
	}
	p := New(c)
	p.NoteDispatched(ClassInteractive, 0)
	p.NoteDispatched(ClassInteractive, 0)
	if p.LowDue() || p.BatchDue() || p.CocoonDue() {
		t.Fatalf("保留位已关，闸仍然到期：low=%v batch=%v cocoon=%v", p.LowDue(), p.BatchDue(), p.CocoonDue())
	}
}

// ── ③ 同 slice 满 N：第 N+1 件不进候选（不前插） ─────────────────────

func TestQueueSliceReserveFifthNotEligible(t *testing.T) {
	items := []Item{
		{Key: "s1-1", Slice: "s1"},
		{Key: "s1-2", Slice: "s1"},
		{Key: "s1-3", Slice: "s1"},
		{Key: "s1-4", Slice: "s1"},
		{Key: "s1-5", Slice: "s1"}, // 第 5 件 —— 必须被挡
		{Key: "s2-1", Slice: "s2"},
		{Key: "plain"}, // 无片身份 —— 永不被挡
	}
	keep, blocked := EligibleBySlice(items, map[string]int{"s1": 4, "s2": 0, "": 99}, 4)
	want := []int{5, 6}
	if blocked != 5 {
		t.Fatalf("被挡件数 = %d，want 5（s1 已满 4 件 ⇒ 该片**所有**排队件都得等）", blocked)
	}
	if len(keep) != len(want) {
		t.Fatalf("可竞争下标 = %v，want %v", keep, want)
	}
	for i := range want {
		if keep[i] != want[i] {
			t.Fatalf("可竞争下标 = %v，want %v", keep, want)
		}
	}
	// 上限 <= 0 ⇒ 不限（关闭档一字旧行为）。
	if keep, blocked := EligibleBySlice(items, map[string]int{"s1": 99}, 0); blocked != 0 || len(keep) != len(items) {
		t.Fatalf("capN=0 竟然还挡件：keep=%v blocked=%d", keep, blocked)
	}
	// 还没满（3 < 4）⇒ 该片照常进候选（是上限，不是永久封禁）。
	if keep, blocked := EligibleBySlice(items, map[string]int{"s1": 3}, 4); blocked != 0 || len(keep) != len(items) {
		t.Fatalf("s1 只跑 3 件就被挡了：keep=%v blocked=%d", keep, blocked)
	}
}

// ── ④ 解释面：说的就是判的那一件 ─────────────────────────────────────

func TestQueuePickExplainNamesWinnerAndRanking(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	p := New(DefaultConfig())
	items := []Item{
		{Key: "fresh", Class: ClassBatch, Enqueued: now},
		{Key: "wait31", Class: ClassBatch, Enqueued: now.Add(-31 * time.Second)},
	}

	d, ok := p.Decide(items, "", now, nil)
	if !ok {
		t.Fatal("Decide 说没候选")
	}
	if d.Index != 1 || d.Reason != ReasonScore || d.Winner.Key != "wait31" {
		t.Fatalf("Decide = idx %d reason %q winner %q，want 1/score/wait31", d.Index, d.Reason, d.Winner.Key)
	}
	if len(d.Ranked) != 2 || d.Ranked[0].Key != "wait31" || d.Ranked[1].Key != "fresh" {
		t.Fatalf("排名 = %+v，want [wait31 fresh]", d.Ranked)
	}
	// 明细与 Score **同源**（同一件、同一时刻逐字相等）——否则日志会解释错件。
	for i := range items {
		if got, want := d.Ranked[i].Total, p.Score(items[d.Ranked[i].Index], "", now, nil); got != want {
			t.Fatalf("%s 明细总分 %d ≠ Score %d", d.Ranked[i].Key, got, want)
		}
	}
	if d.Winner.Base != WeightBatch || d.Winner.Aging != AgingStepDefault || d.Winner.Sticky != 0 {
		t.Fatalf("赢家明细 = %+v，want 基础 60 / 老化 10 / 粘性 0", d.Winner)
	}

	e := d.Explain()
	for _, want := range []string{"reason=score", "wait31", "基础 60", "老化 10", "等 31s", "排名 #1 wait31=70"} {
		if !strings.Contains(e, want) {
			t.Fatalf("解释缺 %q：%s", want, e)
		}
	}

	// 保留位放行也要说清「分数面本会选谁」——否则日志里只会看到"分低的先跑"。
	pc := New(Config{ReserveByCount: true})
	for i := 0; i < 4; i++ {
		pc.NoteDispatched(ClassInteractive, 0)
	}
	inter := Item{Key: "inter-fresh", Class: ClassInteractive, Enqueued: now}
	oldBatch := Item{Key: "batch-wait31", Class: ClassBatch, Enqueued: now.Add(-31 * time.Second)}
	d2, ok := pc.Decide([]Item{inter, oldBatch}, "", now, nil)
	if !ok || d2.Reason != ReasonReserved || d2.Winner.Key != "batch-wait31" {
		t.Fatalf("保留位没放行老 batch：%+v", d2)
	}
	e2 := d2.Explain()
	for _, want := range []string{"保留位到期", "分数面本会选 inter-fresh", "reason=reserved"} {
		if !strings.Contains(e2, want) {
			t.Fatalf("保留位解释缺 %q：%s", want, e2)
		}
	}
}

// 编译器保险：math 只在本文件用于一个极小值断言（保留位份额不为 NaN 的边界）。
func TestQueueSharesFinite(t *testing.T) {
	p := New(DefaultConfig())
	p.NoteDispatched(ClassBatch, 0)
	low, batch := p.Shares()
	for _, v := range []float64{low, batch} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("份额读数 = %v（NaN/Inf 会让看板全部失真）", v)
		}
	}
}
