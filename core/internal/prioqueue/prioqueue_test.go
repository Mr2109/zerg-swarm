package prioqueue

// prioqueue_test.go —— 三条必验判据 + 配置不变量 + 老化曲线。
//
// 判据①：高优任务永远优先（含"低档老化饱和/命中粘性也不越档"这一条真正有牙的形态）
// 判据②：低优任务等 30 s 后不会被无限号饿死（交互持续灌入下，低档仍在有限轮内放行）
// 判据③：保留位被批任务占满时，交互任务仍能插队（保留位是地板，不是围墙）

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC)

func item(key string, c Class, wait time.Duration) Item {
	return Item{Key: key, Class: c, Enqueued: t0.Add(-wait)}
}

// prefillLowServed —— 把低档三本账都还到 ≤ 0（"刚服务过低档"的摆位）。
//
// ★ 为什么需要两件茧：batch 一件 120 s 在容量账上等于 4 个茧槽位 ⇒ 只服务 batch 时
//
//	cocoon 那本账仍然欠着（+30 s 的量级），保留轮就会为 cocoon 触发 —— 那是判据②的
//	形态，不是判据①要测的"老化会不会越档"。这里显式把三本账都还平。
func prefillLowServed(t *testing.T, p *Picker) {
	t.Helper()
	p.NoteDispatched(ClassBatch, 0)
	p.NoteDispatched(ClassCocoon, 0)
	p.NoteDispatched(ClassCocoon, 0)
	if low, coc, batch := p.Debts3(); low > 0 || coc > 0 || batch > 0 {
		t.Fatalf("摆位没还平：债 low=%v cocoon=%v batch=%v（保留位会介入，这一格就测歪了）", low, coc, batch)
	}
}

// ── 配置不变量 ────────────────────────────────────────────────────

func TestConfigInvariants(t *testing.T) {
	if err := DefaultConfig().Check(); err != nil {
		t.Fatalf("缺省配置自检不过：%v", err)
	}
	// 粘性加分调到档差−封顶=10 以上 ⇒ 必须红（这正是判据①的算术地基）
	bad := DefaultConfig()
	bad.AffinityBonus = 30
	if err := bad.Check(); err == nil {
		t.Fatal("粘性加分 30（50+30=80 ≥ 档差 60）竟然通过了自检 —— 判据①失去算术保证")
	}
	bad2 := DefaultConfig()
	bad2.AgingCap = 80
	if err := bad2.Check(); err == nil {
		t.Fatal("老化封顶 80（≥ 档差 60）竟然通过了自检")
	}
}

// 档序的算术证明：把边界值直接怼上去，而不是"跑一遍看着像"。
func TestClassOrderCannotInvert(t *testing.T) {
	p := New(DefaultConfig())
	sticky := Sticky{}
	sticky.Bind("cocoon-x", "dev-a", t0)

	worstBatch := p.Score(Item{Key: "b", Class: ClassBatch, Enqueued: t0.Add(-24 * time.Hour), Sticky: "cocoon-x"}, "dev-a", t0, sticky)
	bestFreshCocoon := p.Score(Item{Key: "c", Class: ClassCocoon, Enqueued: t0}, "dev-a", t0, sticky)
	if !(worstBatch < bestFreshCocoon) {
		t.Fatalf("等 24 h 的 batch(%d) 追上了刚到的 cocoon(%d)", worstBatch, bestFreshCocoon)
	}

	worstCocoon := p.Score(Item{Key: "c", Class: ClassCocoon, Enqueued: t0.Add(-24 * time.Hour), Sticky: "cocoon-x"}, "dev-a", t0, sticky)
	bestFreshInter := p.Score(Item{Key: "i", Class: ClassInteractive, Enqueued: t0}, "", t0, sticky)
	if !(worstCocoon < bestFreshInter) {
		t.Fatalf("等 24 h 的 cocoon(%d) 追上了刚到的 interactive(%d)", worstCocoon, bestFreshInter)
	}
	t.Logf("边界读数：batch 饱和=%d < cocoon 新到=%d；cocoon 饱和=%d < interactive 新到=%d",
		worstBatch, bestFreshCocoon, worstCocoon, bestFreshInter)
}

func TestAgingCurve(t *testing.T) {
	p := New(DefaultConfig())
	want := map[time.Duration]int{
		0:                 0,
		29 * time.Second:  0,
		30 * time.Second:  10,
		59 * time.Second:  10,
		60 * time.Second:  20,
		90 * time.Second:  30,
		120 * time.Second: 40,
		150 * time.Second: 50,
		10 * time.Minute:  50, // 封顶
		24 * time.Hour:    50,
	}
	for w, exp := range want {
		if got := p.AgingScore(w); got != exp {
			t.Fatalf("老化(%v) = %d，want %d", w, got, exp)
		}
	}
}

// ── 判据① 高优任务永远优先 ────────────────────────────────────────

func TestCriterion1_HighPriorityAlwaysWins(t *testing.T) {
	p := New(DefaultConfig())

	t.Run("同代-交互先于茧先于后台", func(t *testing.T) {
		cands := []Item{item("batch", ClassBatch, 0), item("cocoon", ClassCocoon, 0), item("inter", ClassInteractive, 0)}
		idx, reason, ok := p.Pick(cands, "", t0, nil)
		if !ok || cands[idx].Key != "inter" || reason != ReasonScore {
			t.Fatalf("选了 %q（reason=%s），want inter", cands[idx].Key, reason)
		}
	})

	t.Run("后台老化到饱和也不越档", func(t *testing.T) {
		// 账上低档份额充足 ⇒ 保留位不介入，纯比分数 —— 这才是判据①的真正形态
		p.Reset()
		// ★ 摆位必须让保留位**不介入**，否则这一格测的就不是"老化会不会越档"了。
		// 三本账都要还平：batch 一件（120 s = 4 个茧槽位）之后，cocoon 账上真的还欠着
		// 服务（复核修法加的第三本账），所以要再服务两件茧才把 owedCocoon 还到 ≤ 0。
		prefillLowServed(t, p)
		p.NoteDispatched(ClassInteractive, 0)
		cands := []Item{item("old-batch", ClassBatch, 10*time.Minute), item("new-inter", ClassInteractive, 0)}
		idx, _, _ := p.Pick(cands, "", t0, nil)
		if cands[idx].Key != "new-inter" {
			t.Fatalf("等 10 分钟的 batch 抢在了刚到 interactive 前面 —— 老化越档了")
		}
	})

	t.Run("茧档老化到饱和也不越交互", func(t *testing.T) {
		p.Reset()
		// ★ 摆位必须让保留位**不介入**，否则这一格测的就不是"老化会不会越档"了。
		// 同上一格：三本账都要还平（含 cocoon 自己那本），否则 cocoon 是**真被欠账**才被放行，
		// 那测的是判据②而不是判据①。
		prefillLowServed(t, p)
		p.NoteDispatched(ClassInteractive, 0)
		cands := []Item{item("old-cocoon", ClassCocoon, time.Hour), item("new-inter", ClassInteractive, 0)}
		idx, _, _ := p.Pick(cands, "", t0, nil)
		if cands[idx].Key != "new-inter" {
			t.Fatalf("等 1 小时的 cocoon 抢在了刚到 interactive 前面")
		}
	})

	t.Run("保留轮不会被刚入队的低档空转掉", func(t *testing.T) {
		// 债到期，但队列里的低档只等了 1 s（不够 ReserveMinWait）⇒ 保留轮不触发，交互照样先
		p.Reset()
		p.NoteDispatched(ClassInteractive, time.Hour) // 交互独吞 1 小时 ⇒ 债到期
		cands := []Item{item("fresh-batch", ClassBatch, time.Second), item("inter", ClassInteractive, 0)}
		idx, _, _ := p.Pick(cands, "", t0, nil)
		if cands[idx].Key != "inter" {
			t.Fatalf("保留位被一个只等了 1 s 的 batch 空转了，交互被挤后")
		}
	})
}

// ── 判据② 低优不会被无限号饿死 ────────────────────────────────────

// 场景：交互持续灌入（每轮都有新的 interactive 在等），槽位只有一个 ⇒ 每轮只放一件。
// 断言：batch 在 ≤ N 轮内被放行，且原因是保留位（不是碰巧）。
func TestCriterion2_LowClassNotStarved(t *testing.T) {
	p := New(DefaultConfig())
	batch := item("batch", ClassBatch, 31*time.Second)
	servedAt := -1
	for round := 1; round <= 12; round++ {
		now := t0.Add(time.Duration(round-1) * time.Second)
		cands := []Item{
			batch,
			{Key: "i1", Class: ClassInteractive, Enqueued: now},
			{Key: "i2", Class: ClassInteractive, Enqueued: now},
		}
		idx, reason, _ := p.Pick(cands, "", now, nil)
		chosen := cands[idx]
		p.NoteDispatched(chosen.Class, 0)
		if chosen.Key == "batch" {
			servedAt = round
			if reason != ReasonReserved && reason != ReasonReservedBatch {
				t.Fatalf("batch 是被 %s 选中的 —— 应当是保留位放行", reason)
			}
			break
		}
	}
	if servedAt < 0 {
		t.Fatal("交互持续灌入 12 轮，batch 一次都没被放行 —— 饿死了")
	}
	if servedAt > ReserveNDefault {
		t.Fatalf("batch 第 %d 轮才放行，超过保留位上限 %d", servedAt, ReserveNDefault)
	}
	t.Logf("交互持续灌入下，batch 在第 %d 轮被保留位放行（上限 %d）", servedAt, ReserveNDefault)
}

// 反向保留位（设计 缺漏 #7）：cocoon 洪水不能淹死 batch。
// ★ 这条只有在 batch 单独有一本账时才成立 —— 单本账下 cocoon 每派一件都在清零 batch 的债。
func TestCriterion2_ReservationProtectsBatchFromCocoonFlood(t *testing.T) {
	p := New(DefaultConfig())
	batch := item("batch", ClassBatch, 45*time.Second)
	for round := 1; round <= 5; round++ {
		now := t0.Add(time.Duration(round-1) * time.Second)
		cands := []Item{batch, {Key: "c", Class: ClassCocoon, Enqueued: now}}
		idx, _, _ := p.Pick(cands, "", now, nil)
		chosen := cands[idx]
		p.NoteDispatched(chosen.Class, 0)
		if chosen.Key == "batch" {
			if round > ReserveNDefault {
				t.Fatalf("batch 第 %d 轮才放行，超过 %d", round, ReserveNDefault)
			}
			t.Logf("cocoon 洪水下，batch 第 %d 轮放行", round)
			return
		}
	}
	t.Fatal("cocoon 洪水 5 轮，batch 一次都没放行")
}

// 反向账必须独立：cocoon 洪水喂的是公共账，**不能**把 batch 的债清零
// （单本账实现的真实行为就是 cocoon 每派一件都把 batch 的债清零 ⇒ batch 永远等不到保留轮）。
func TestCriterion2_ReverseLedgerIsIndependent(t *testing.T) {
	p := New(DefaultConfig())
	for i := 0; i < 1200; i++ { // 10 小时的 cocoon（1200 × 30 s）
		p.NoteDispatched(ClassCocoon, 0)
	}
	_, batchDebt := p.Debts()
	if batchDebt <= 0 {
		t.Fatalf("cocoon 跑了 10 小时，batch 的债 = %v（应当为正：batch 一件没跑）", batchDebt)
	}
	t.Logf("cocoon 洪水 10 小时后：batch 债 = %v（仍被欠）", batchDebt)
}

// 信用上限：负载形态从"批量为主"切成"交互为主"时，历史不许长期替现在做决定。
// 这条钉的是一条真会出事的路径：份额若不设上限，先跑三天批量再切交互，
// 低档会连续几小时拿不到保留轮（≈ 静默饿死，只是慢一点）。
func TestCreditCapBoundsHistory(t *testing.T) {
	p := New(DefaultConfig())
	for i := 0; i < 3600; i++ { // 30 小时的 cocoon：把"累计份额"彻底拉满
		p.NoteDispatched(ClassCocoon, 0)
	}
	lowDebt, _ := p.Debts()
	if lowDebt >= 0 {
		t.Fatalf("cocoon 30 小时后非交互仍被欠服务（%v）—— 债的正负号反了", lowDebt)
	}
	// 切成交互为主：还账要多久？
	const dur = 5 * time.Second
	var paidAfter time.Duration
	for i := 0; i < 1000; i++ {
		p.NoteDispatched(ClassInteractive, dur)
		if p.LowDue() {
			paidAfter = time.Duration(i+1) * dur
			break
		}
	}
	// 上限 = (N−1)/N × 最长名义时长 = 90 s ⇒ 以 1/N 的速率还 ⇒ 360 s 还平，
	// 再派一件才真正 > 0（严格正数才判欠账）⇒ 上界 = 360 s + 一件交互时长。
	want := time.Duration(DefaultConfig().ReserveN)*90*time.Second + 5*time.Second
	if paidAfter == 0 || paidAfter > want {
		t.Fatalf("形态切换后 %v 才重新起保，超过上限 %v（信用没被夹逼 ⇒ 低档会静默饿死几小时）",
			paidAfter, want)
	}
	t.Logf("形态切换后 %v 内重新起保（上限 %v）", paidAfter, want)
}

// ── 判据③ 保留位被批任务占满时交互仍能插队 ────────────────────────

// 「保留位被批任务占满」的两种形态：
//
//	A. 批件洪水已经把保留位的**资格**占满（4 件都等够 45 s+）⇒ 新到交互必须直接插到它们前面
//	   （保留位是"谁能吃保留轮"的资格，不是"交互不准入"的门闸）。
//	B. 一次保留放行之后 ⇒ 交互**立刻**恢复优先，不被"保留位已占用"继续挡；
//	   而且保留轮只吃**一次**，不是连吃到低档份额补满。
func TestCriterion3_InteractiveJumpsReservedSlot(t *testing.T) {
	p := New(DefaultConfig())
	flood := []Item{
		item("b1", ClassBatch, 45*time.Second),
		item("b2", ClassBatch, 50*time.Second),
		item("b3", ClassBatch, 55*time.Second),
		item("b4", ClassBatch, 60*time.Second),
	}

	// A. 账上空 ⇒ 交互插队（保留轮不触发）
	cands := append([]Item{item("i1", ClassInteractive, 0)}, flood...)
	idx, reason, _ := p.Pick(cands, "", t0, nil)
	if cands[idx].Key != "i1" || reason != ReasonScore {
		t.Fatalf("批件占满保留位后交互没能插队：选了 %q（reason=%s）", cands[idx].Key, reason)
	}
	p.NoteDispatched(cands[idx].Class, 0)

	// 低档份额为 0 ⇒ 债到期 ⇒ 保留轮放行一件批件（只放一件）
	cands = append([]Item{item("i2", ClassInteractive, 0)}, flood...)
	idx, reason, _ = p.Pick(cands, "", t0.Add(time.Second), nil)
	if cands[idx].Class != ClassBatch {
		t.Fatalf("债到期却没放行批件：选了 %q（reason=%s）", cands[idx].Key, reason)
	}
	if reason != ReasonReservedBatch && reason != ReasonReserved {
		t.Fatalf("保留轮原因串不对：%s", reason)
	}
	p.NoteDispatched(cands[idx].Class, 0)

	// B. 保留轮过后 ⇒ 交互立刻恢复（不被"保留位已占用"继续挡）
	cands = append([]Item{item("i3", ClassInteractive, 0)}, flood...)
	idx, reason, _ = p.Pick(cands, "", t0.Add(2*time.Second), nil)
	if cands[idx].Class != ClassInteractive {
		t.Fatalf("保留轮刚过，交互仍被压着：选了 %q（reason=%s）", cands[idx].Key, reason)
	}
	ls, bs := p.Shares()
	t.Logf("保留轮节奏：交互 → 批(保留) → 交互；份额 low=%.2f batch=%.2f", ls, bs)

	// C. 份额补上以后，连批件洪水都挡不住交互（地板不变成围墙）
	cands = append([]Item{item("i4", ClassInteractive, 0)}, flood...)
	idx, _, _ = p.Pick(cands, "", t0.Add(3*time.Second), nil)
	if cands[idx].Class != ClassInteractive {
		t.Fatalf("份额健康时交互仍被批件挤后：选了 %q", cands[idx].Key)
	}
}

// 保留位不得被"刚入队的低档"空转掉（否则交互会被一个只等 5 s 的 batch 挤掉）。
func TestReservationIgnoresYoungLowClass(t *testing.T) {
	p := New(DefaultConfig())
	p.NoteDispatched(ClassInteractive, time.Hour) // 交互独吞 1 小时 ⇒ 债到期
	cands := []Item{item("young-batch", ClassBatch, 5*time.Second), item("inter", ClassInteractive, 0)}
	idx, reason, _ := p.Pick(cands, "", t0, nil)
	if cands[idx].Key != "inter" {
		t.Fatalf("保留轮被只等 5 s 的 batch 占了（reason=%s）", reason)
	}
}

// ── 设备粘性 ──────────────────────────────────────────────────────

func TestDeviceAffinityBonusAndNoPenalty(t *testing.T) {
	p := New(DefaultConfig())
	sticky := Sticky{}
	sticky.Bind("cocoon-a", "dev-1", t0)

	hit := p.Score(Item{Key: "x", Class: ClassCocoon, Enqueued: t0, Sticky: "cocoon-a"}, "dev-1", t0, sticky)
	miss := p.Score(Item{Key: "x", Class: ClassCocoon, Enqueued: t0, Sticky: "cocoon-a"}, "dev-2", t0, sticky)
	none := p.Score(Item{Key: "y", Class: ClassCocoon, Enqueued: t0}, "dev-2", t0, sticky)

	if hit != WeightCocoon+AffinityBonusDefault {
		t.Fatalf("命中共设备 = %d，want %d", hit, WeightCocoon+AffinityBonusDefault)
	}
	if miss != WeightCocoon {
		t.Fatalf("不命中被扣分了：%d，want %d（不命中不惩罚）", miss, WeightCocoon)
	}
	if none != WeightCocoon {
		t.Fatalf("无粘性键 = %d，want %d（单设备零开销）", none, WeightCocoon)
	}
	if got := p.Score(Item{Key: "x", Class: ClassCocoon, Enqueued: t0, Sticky: "cocoon-a"}, "", t0, sticky); got != WeightCocoon {
		t.Fatalf("单设备时粘性仍加了分：%d", got)
	}

	later := t0.Add(AffinityTTLDefault + time.Second)
	if _, ok := sticky.Lookup("cocoon-a", later, AffinityTTLDefault); ok {
		t.Fatal("粘性过期后仍然命中（设备挂了会把人永久绑死）")
	}
}

func TestDeviceAffinityBreaksTieDeterministically(t *testing.T) {
	p := New(DefaultConfig())
	sticky := Sticky{}
	sticky.Bind("cocoon-a", "dev-1", t0)
	// 同档同等待 ⇒ 命中粘性的那件先（"同茧 20 连发 ⇒ 全落同设备"的决策面）
	cands := []Item{
		{Key: "other", Class: ClassCocoon, Enqueued: t0.Add(-time.Second)},
		{Key: "same-cocoon", Class: ClassCocoon, Enqueued: t0.Add(-time.Second), Sticky: "cocoon-a"},
	}
	idx, _, _ := p.Pick(cands, "dev-1", t0, sticky)
	if cands[idx].Key != "same-cocoon" {
		t.Fatalf("粘性没破平局：选了 %q", cands[idx].Key)
	}
	// 不命中设备时不得反向惩罚 → 两件等分，按 Key 字典序（确定性）
	cands2 := []Item{
		{Key: "b-other", Class: ClassCocoon, Enqueued: t0.Add(-time.Second)},
		{Key: "a-cocoon", Class: ClassCocoon, Enqueued: t0.Add(-time.Second), Sticky: "cocoon-a"},
	}
	idx2, _, _ := p.Pick(cands2, "dev-2", t0, sticky)
	if cands2[idx2].Key != "a-cocoon" {
		t.Fatalf("平局不是按 Key 确定性断的：选了 %q", cands2[idx2].Key)
	}
}

// ── 杂项语义 ──────────────────────────────────────────────────────

func TestParseClass(t *testing.T) {
	cases := map[string]Class{"": ClassCocoon, "cocoon": ClassCocoon, "batch": ClassBatch, "interactive": ClassInteractive, " INTERACTIVE ": ClassInteractive}
	for s, want := range cases {
		got, err := ParseClass(s)
		if err != nil || got != want {
			t.Fatalf("ParseClass(%q) = (%v,%v)，want %v", s, got, err, want)
		}
	}
	if _, err := ParseClass("urgent"); err == nil {
		t.Fatal("未知 class 必须报错（✗ 不许静默降档）")
	}
	if ClassOrDefault("urgent") != ClassCocoon {
		t.Fatal("宽松解析应落中间档（Q-F）")
	}
}

func TestNoteDispatchedLedger(t *testing.T) {
	p := New(DefaultConfig())

	p.NoteDispatched(ClassInteractive, 0)
	low, batch, all := p.Noted()
	if low != 0 || batch != 0 || all != NominalInteractiveDefault {
		t.Fatalf("交互件喂了低档账：low=%v batch=%v all=%v", low, batch, all)
	}

	p.NoteDispatched(ClassCocoon, 0)
	low, batch, all = p.Noted()
	if low != NominalCocoonDefault || batch != 0 {
		t.Fatalf("cocoon 应喂正向账不喂反向账：low=%v batch=%v all=%v", low, batch, all)
	}

	p.NoteDispatched(ClassBatch, 0)
	low, batch, all = p.Noted()
	if low != NominalCocoonDefault+NominalBatchDefault || batch != NominalBatchDefault {
		t.Fatalf("batch 应同时喂两本账：low=%v batch=%v all=%v", low, batch, all)
	}

	// 传实测时长覆盖名义值
	p.Reset()
	p.NoteDispatched(ClassBatch, 7*time.Second)
	if _, _, all = p.Noted(); all != 7*time.Second {
		t.Fatalf("实测时长没覆盖名义值：%v", all)
	}

	// 份额读数
	p.Reset()
	p.NoteDispatched(ClassInteractive, 5*time.Second)
	p.NoteDispatched(ClassBatch, 15*time.Second)
	if ls, bs := p.Shares(); ls != 0.75 || bs != 1.0 {
		t.Fatalf("份额读数错：low=%.2f batch=%.2f", ls, bs)
	}
}
