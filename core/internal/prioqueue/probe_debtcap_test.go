package prioqueue

// probe_debtcap_test.go —— 正债上限（2026-10-27 残余修复）的判据与读数。
//
// 形态（P1 三修 README §8 报的残余）：茧独吞 30 h 之后来一件 batch。
// 债是累计的 ⇒ 缺席被记成透支；不封顶时 BatchDue 连续为真 300 轮（7h30m ÷ 90 s 净还），
// 300 轮里交互一件都拿不到 —— "保留轮只吃一次"在那一段失效。
//
// 本文件对**三种树**都能编译（判据用接口探测，不直接引用新 API）：
//   trees/base    P1+三修 原样（无上限）  ⇒ 格①/②/④ 必红
//   trees/cap     加了正债上限            ⇒ 全绿
//   trees/nc-nocap 去掉夹逼（消融）        ⇒ 格① 必回原值

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// prefillMonopoly —— 让某档独吞 hours 小时（按名义时长记账）。
func prefillMonopoly(p *Picker, c Class, hours int) {
	perHour := int(time.Hour / DefaultConfig().Nominal(c))
	for i := 0; i < hours*perHour; i++ {
		p.NoteDispatched(c, 0)
	}
}

// capView —— 上限读数（老树没有这套 API ⇒ ok=false）。
type capView struct {
	ok                             bool
	capLow, capCocoon, capBatch    time.Duration
	clipLow, clipCocoon, clipBatch time.Duration
	line                           string
	budget                         [3]float64 // low / cocoon / batch 的"最多连吃轮数"预算
}

func readCapView(p *Picker) capView {
	var v capView
	if x, ok := any(p).(interface {
		DebtCaps3() (time.Duration, time.Duration, time.Duration)
	}); ok {
		v.ok = true
		v.capLow, v.capCocoon, v.capBatch = x.DebtCaps3()
	}
	if x, ok := any(p).(interface {
		Truncated() (time.Duration, time.Duration, time.Duration)
	}); ok {
		v.clipLow, v.clipCocoon, v.clipBatch = x.Truncated()
	}
	if x, ok := any(p).(interface{ CapLine() string }); ok {
		v.line = x.CapLine()
	}
	if x, ok := any(p).(interface {
		ReserveRoundsBudget() (float64, float64, float64)
	}); ok {
		l, c, b := x.ReserveRoundsBudget()
		v.budget = [3]float64{l, c, b}
	}
	return v
}

// capProbe —— "茧独吞 30 h → 一件 batch 与一件交互同时到来"的读数。
//
// ★ 交互件是**一件、一直排着**（不每轮换新）：这样"它第几轮被放行"才等于
//
//	"用户的点击等了几轮"。每轮换新的写法会让每件交互都只等 0 轮，把饿死量藏起来
//	—— 与 P1 三修里 harness 污染是同一个错法（读数看着漂亮、实际没测到）。
type capProbe struct {
	debtAtArrival time.Duration // batch 到来那一刻的 owedBatch（不封顶时会很大）
	batchRun      int           // batch 被派发后**连续**吃了几轮（连吃轮数）
	interRound    int           // 交互件（第 1 轮就在队里）第几轮被放行（0 = 2000 轮内没放行）
	interWait     int           // 交互等了几轮 = interRound − 1
	capView       capView
}

func runCapProbe(p *Picker) capProbe {
	base := time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)
	prefillMonopoly(p, ClassCocoon, 30) // 30 h 茧
	_, _, debtAtArrival := p.Debts3()

	res := capProbe{debtAtArrival: debtAtArrival, capView: readCapView(p)}

	// 30 h 之后：一件 batch（已等 10 min）＋ 一件交互（第 1 轮到达，之后一直排着）。单槽。
	click := Item{Key: "i-click", Class: ClassInteractive, Enqueued: base}
	for round := 1; round <= 2000; round++ {
		now := base.Add(time.Duration(round) * time.Second)
		cands := []Item{
			click,
			{Key: "b-wait", Class: ClassBatch, Enqueued: base.Add(-600 * time.Second)},
		}
		idx, _, ok := p.Pick(cands, "", now, nil)
		if !ok {
			continue
		}
		chosen := cands[idx]
		p.NoteDispatched(chosen.Class, 0)
		if chosen.Class == ClassBatch {
			if res.interRound > 0 {
				break // 连吃已经断了
			}
			res.batchRun++
			continue
		}
		res.interRound = round
		res.interWait = round - 1 // 第 1 轮就到达 ⇒ 等了 round−1 轮
		break
	}
	return res
}

// TestDebtCapCell1_BatchConsecutiveRounds —— 格①：茧独吞 30 h 后一件 batch 到来，连吃轮数必须 ≤ 上限。
func TestDebtCapCell1_BatchConsecutiveRounds(t *testing.T) {
	res := runCapProbe(New(DefaultConfig()))
	v := res.capView
	t.Logf("【格①】30 h 茧后来一件 batch：债=%v · batch 连吃 %d 轮 · 交互等 %d 轮 · %s",
		res.debtAtArrival, res.batchRun, res.interWait, v.line)
	if !v.ok {
		// 老树没有上限 API ⇒ 这里就是要红（证明封顶是承重的）
		t.Fatalf("这棵树没有正债上限（DebtCaps3 不存在）：batch 连吃 %d 轮 = 交互等 %d 轮",
			res.batchRun, res.interWait)
	}
	budget := v.budget[2] // batch 的上限折成"可连吃轮数"
	if float64(res.batchRun) > budget+0.001 {
		t.Fatalf("batch 连吃 %d 轮，超过上限预算 %.2f 轮（债=%v 上限=%v）", res.batchRun, budget, res.debtAtArrival, v.capBatch)
	}
	if res.interWait > int(mathCeil(budget)) {
		t.Fatalf("交互等了 %d 轮，超过上限预算 %.2f", res.interWait, budget)
	}
}

func mathCeil(f float64) float64 {
	if f <= 0 {
		return 0
	}
	n := float64(int64(f))
	if n < f {
		n++
	}
	return n
}

// TestDebtCapCell2_InteractiveStillJumps —— 格②：极端之后再来交互，仍能插队。
func TestDebtCapCell2_InteractiveStillJumps(t *testing.T) {
	res := runCapProbe(New(DefaultConfig()))
	t.Logf("【格②】极端之后：batch 连吃 %d 轮，交互（第 1 轮到达）第 %d 轮被放行 = 等 %d 轮",
		res.batchRun, res.interRound, res.interWait)
	if res.interRound == 0 {
		t.Fatalf("batch 连吃 %d 轮后交互一直没被放行（2000 轮内）—— 保留位成了围墙", res.batchRun)
	}
	if res.interWait > 2 {
		t.Fatalf("交互等了 %d 轮才被插队放行（>2）—— 历史透支还在兑现", res.interWait)
	}
}

// TestDebtCapCell3_NoStarvation400 —— 格③：封顶不许把 batch 饿死（400 轮三档计数）。
func TestDebtCapCell3_NoStarvation400(t *testing.T) {
	p := New(DefaultConfig())
	res := runProbe400(p)
	v := readCapView(p)
	t.Logf("【格③】400 轮：%s", res)
	t.Logf("【格③】%s", v.line)
	if res.counts[ClassCocoon] == 0 || res.counts[ClassBatch] == 0 {
		t.Fatalf("封顶后低档饿死：cocoon=%d batch=%d", res.counts[ClassCocoon], res.counts[ClassBatch])
	}
	if res.lastGap[ClassBatch] > 120 {
		t.Fatalf("batch 最大派发间隔 %d 轮（>120）—— 封顶把它饿着了", res.lastGap[ClassBatch])
	}
	if res.lastGap[ClassCocoon] > 120 {
		t.Fatalf("cocoon 最大派发间隔 %d 轮（>120）", res.lastGap[ClassCocoon])
	}
}

// TestDebtCapCell4_TruncationRecorded —— 格④：债被截断时必须留下可读记录（不许静默丢）。
func TestDebtCapCell4_TruncationRecorded(t *testing.T) {
	p := New(DefaultConfig())
	prefillMonopoly(p, ClassCocoon, 30)
	v := readCapView(p)
	_, _, debt := p.Debts3()
	if !v.ok {
		t.Fatalf("这棵树没有正债上限，也就没有截断记录（债=%v 全额挂着）", debt)
	}
	// 30 h × 30 s 茧 ⇒ batch 那本账若不封顶会累积 30h/N = 7h30m = 27000 s
	const unbounded = 27000 * time.Second
	if got := v.clipBatch + debt; got != unbounded {
		t.Fatalf("对账不平：累计截断 %v + 当前债 %v = %v，应为 %v（有量被静默丢）",
			v.clipBatch, debt, got, unbounded)
	}
	if v.clipBatch <= 0 {
		t.Fatalf("30 h 茧之后 batch 债没被截断（累计截断=0）—— 上限没生效")
	}
	if !strings.Contains(v.line, "batch") || !strings.Contains(v.line, "截断") {
		t.Fatalf("截断发生了但没有可读记录：%q", v.line)
	}
	t.Logf("【格④】%s", v.line)
	t.Logf("【格④】对账：累计截断 %v + 当前债 %v = %v（不封顶会是 %v）", v.clipBatch, debt, v.clipBatch+debt, unbounded)
}

// TestDebtCapAllGatesBounded —— 守卫：三本账都要有上限（漏一本就会从那一本漏出长连吃）。
func TestDebtCapAllGatesBounded(t *testing.T) {
	p := New(DefaultConfig())
	v := readCapView(p)
	if !v.ok {
		t.Fatalf("没有正债上限")
	}
	if v.capLow <= 0 || v.capCocoon <= 0 || v.capBatch <= 0 {
		t.Fatalf("有账没封顶：low=%v cocoon=%v batch=%v", v.capLow, v.capCocoon, v.capBatch)
	}
	for i, b := range v.budget {
		if b > 1.0001 {
			t.Fatalf("第 %d 本账的预算 %.3f 轮 > 1（上限取松了）", i, b)
		}
	}
	t.Logf("【守卫】上限 low=%v cocoon=%v batch=%v · 预算(轮) low=%.1f cocoon=%.1f batch=%.1f",
		v.capLow, v.capCocoon, v.capBatch, v.budget[0], v.budget[1], v.budget[2])
}

// TestDebtCapShapeSwitchRearm —— 30 h 茧后切交互：cocoon 闸多久重新到期（与 P1 三修读数对拍）。
func TestDebtCapShapeSwitchRearm(t *testing.T) {
	p := New(DefaultConfig())
	prefillMonopoly(p, ClassCocoon, 30)
	rearm := -1
	for i := 1; i <= 2000; i++ {
		p.NoteDispatched(ClassInteractive, 0)
		if p.CocoonDue() {
			rearm = i
			break
		}
	}
	low, coc, batch := p.Debts3()
	t.Logf("茧独吞 30h 后切交互：CocoonDue 第 %d 轮重新到期；终局债 low=%v cocoon=%v batch=%v",
		rearm, low, coc, batch)
	if rearm <= 0 {
		t.Fatalf("cocoon 闸再也没到期")
	}
}

// TestDebtCapPoolGateBounded —— 守卫：**池级**那本账也不能透支（只修 batch 那一本会漏这里）。
//
// 形态：交互独吞 30 h（三本账全被打到正侧上限），此时 cocoon/batch 各来一件并继续有交互涌入。
// 不封顶时 owedLow 同样累积到 7h30m，池级闸会连续放行低档 —— 交互被挡几百轮。
func TestDebtCapPoolGateBounded(t *testing.T) {
	p := New(DefaultConfig())
	prefillMonopoly(p, ClassInteractive, 30)
	low, coc, batch := p.Debts3()
	v := readCapView(p)
	t.Logf("【守卫·池级】交互独吞 30 h 后债 low=%v cocoon=%v batch=%v · %s", low, coc, batch, v.line)

	base := time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)
	run, interAt := 0, 0
	for round := 1; round <= 2000; round++ {
		now := base.Add(time.Duration(round) * time.Second)
		cands := []Item{
			{Key: fmt.Sprintf("i-%04d", round), Class: ClassInteractive, Enqueued: now},
			{Key: "c-wait", Class: ClassCocoon, Enqueued: base.Add(-600 * time.Second)},
			{Key: "b-wait", Class: ClassBatch, Enqueued: base.Add(-600 * time.Second)},
		}
		idx, _, _ := p.Pick(cands, "", now, nil)
		chosen := cands[idx]
		p.NoteDispatched(chosen.Class, 0)
		if chosen.Class != ClassInteractive {
			run++
			continue
		}
		interAt = round
		break
	}
	t.Logf("【守卫·池级】低档连吃 %d 轮后第 %d 轮交互被放行", run, interAt)
	if interAt == 0 {
		t.Fatalf("低档连吃 %d 轮后交互一直没被放行", run)
	}
	// ★ 上界是**常数**，与历史长度无关：低档连吃轮数 = O(账本数) 的小常数（实测 4），
	// 而不是 2000+。为什么会 >1：cocoon 走完自己的闸会给池级账喂 +7.5 s，池级闸随即到期，
	// 于是"茧一轮 + 池级一轮"来回一两次才衰完（这是"三本账减法项不同"的必然耦合，不是 bug）。
	// 这里钉的是"不随历史增长"，不是"恰好 1"。
	const constantBound = 8
	if run > constantBound {
		t.Fatalf("低档连吃 %d 轮（>常数上界 %d）—— 池级那本账没封顶或有闸漏了", run, constantBound)
	}
}
