package prioqueue

// probe_cocoon_400_test.go —— 独立复核用的生产路径探针（不进仓交付面，属修复包的旁证）。
//
// 复现 400 轮形态：交互每轮新到（5 s）、cocoon/batch 各有一件已等 10 min、单槽 ⇒ 每轮只放一件。
// 这正是 Picker.Pick 的真实调用形态（候选清单 + 当前时刻），不是模拟器的批量派发。
//
// 两份读数：
//   - TestProbe400Rounds        只打印：三档派发数 / 原因分布 / 终局三本债（✗ 不判据）
//   - TestReserveBothLowClasses 判据：cocoon > 0 且 batch > 0（去掉修法必红）

import (
	"fmt"
	"sort"
	"testing"
	"time"
)

const probeRounds = 400

type probeRun struct {
	counts  map[Class]int
	reasons map[string]int
	lastGap map[Class]int // 该类两次派发之间的最大轮数间隔（0 = 只派过一次）
	low     time.Duration
	cocoon  time.Duration
	batch   time.Duration
}

func runProbe400(p *Picker) probeRun {
	base := time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)
	res := probeRun{counts: map[Class]int{}, reasons: map[string]int{}, lastGap: map[Class]int{}}
	lastAt := map[Class]int{ClassCocoon: -1, ClassBatch: -1, ClassInteractive: -1}
	for round := 1; round <= probeRounds; round++ {
		now := base.Add(time.Duration(round) * time.Second)
		cands := []Item{
			{Key: fmt.Sprintf("i-%03d", round), Class: ClassInteractive, Enqueued: now}, // 每轮新到
			{Key: "c-wait", Class: ClassCocoon, Enqueued: base.Add(-600 * time.Second)},
			{Key: "b-wait", Class: ClassBatch, Enqueued: base.Add(-600 * time.Second)},
		}
		idx, reason, ok := p.Pick(cands, "", now, nil)
		if !ok {
			continue
		}
		chosen := cands[idx]
		res.counts[chosen.Class]++
		res.reasons[reason]++
		if lastAt[chosen.Class] >= 0 {
			if gap := round - lastAt[chosen.Class]; gap > res.lastGap[chosen.Class] {
				res.lastGap[chosen.Class] = gap
			}
		}
		lastAt[chosen.Class] = round
		p.NoteDispatched(chosen.Class, 0) // 名义时长：inter 5s / cocoon 30s / batch 120s
	}
	// 三本债读数：修后树有 Debts3；基线树只有两本（cocoon 账不存在 ⇒ 记 0 并标 n/a 由打印呈现）。
	if d3, ok := any(p).(interface {
		Debts3() (time.Duration, time.Duration, time.Duration)
	}); ok {
		res.low, res.cocoon, res.batch = d3.Debts3()
	} else {
		res.low, res.batch = p.Debts()
	}
	return res
}

func (r probeRun) String() string {
	keys := make([]string, 0, len(r.reasons))
	for k := range r.reasons {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	rs := ""
	for _, k := range keys {
		rs += fmt.Sprintf("%s:%d ", k, r.reasons[k])
	}
	return fmt.Sprintf("interactive=%d cocoon=%d batch=%d | 原因[%s] | 终局债 low=%v cocoon=%v batch=%v | 最大派发间隔 inter=%d cocoon=%d batch=%d 轮",
		r.counts[ClassInteractive], r.counts[ClassCocoon], r.counts[ClassBatch], rs,
		r.low, r.cocoon, r.batch,
		r.lastGap[ClassInteractive], r.lastGap[ClassCocoon], r.lastGap[ClassBatch])
}

func TestProbe400Rounds(t *testing.T) {
	res := runProbe400(New(DefaultConfig()))
	t.Logf("400 轮（cocoon/batch 各等 10 min + 交互每轮新到，单槽）：%s", res)
}

// TestReserveBothLowClasses —— 判据：低档两档都必须真的拿到保留轮（互不吞掉）。
func TestReserveBothLowClasses(t *testing.T) {
	res := runProbe400(New(DefaultConfig()))
	t.Logf("%s", res)
	if res.counts[ClassCocoon] == 0 {
		t.Fatalf("cocoon 400 轮一次没派发 —— 被 batch 的反向账吞掉（终局债 cocoon=%v batch=%v）",
			res.cocoon, res.batch)
	}
	if res.counts[ClassBatch] == 0 {
		t.Fatalf("batch 400 轮一次没派发 —— 被 cocoon 饿死（终局债 cocoon=%v batch=%v）",
			res.cocoon, res.batch)
	}
}

// TestProbeShapeSwitchRearm —— 形态切换后 cocoon 闸多久重新到期（"按档独立夹逼"这条的读数）。
//
// 摆位：先让 cocoon 独吞 30 小时（配额历史拉满），再切成交互为主，看第几轮交互之后
// CocoonDue() 重新为真。这就是"历史能不能长期替现在做决定"的那个窗口。
func TestProbeShapeSwitchRearm(t *testing.T) {
	p := New(DefaultConfig())
	for i := 0; i < 3600; i++ { // 30 小时的茧
		p.NoteDispatched(ClassCocoon, 0)
	}
	rearm := -1
	for i := 1; i <= 2000; i++ {
		p.NoteDispatched(ClassInteractive, 0)
		if p.CocoonDue() {
			rearm = i
			break
		}
	}
	low, coc, batch := p.Debts3()
	capLow, capCocoon, capBatch := p.CreditCaps()
	t.Logf("茧独吞 30h 后切交互：CocoonDue 第 %d 轮重新到期（= %v 交互容量）；终局债 low=%v cocoon=%v batch=%v；信用上限 low=%v cocoon=%v batch=%v",
		rearm, time.Duration(rearm)*NominalInteractiveDefault, low, coc, batch, capLow, capCocoon, capBatch)
}
