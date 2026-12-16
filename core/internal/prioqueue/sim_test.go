package prioqueue

// sim_test.go —— 100 件模拟：同一批任务上并排跑四种策略，给四指标（均值 / p95 / 最大 / 饿死）。
//
// 为什么要有这份读数：设计稿 v3 只写了"老化 30 s / 保留位 N=4"，没有数字。没有数字的
// 调度策略无法验收——"看起来公平"不是判据。这份模拟让"改一个数值会怎样"当场可见。
//
// 四种策略：
//
//	legacy —— 现状（master_scheduler.go 的 Less：只看 priority，无老化/无保留位）
//	aging  —— 只开老化（证明"光有老化救不了饿死"：老化封顶 < 档差，永远翻不过档）
//	count  —— 保留位按**派发次数**记账（设计稿字面口径）
//	full   —— 保留位按**槽位秒**记账（本补丁缺省，读数见 README）
//
// 场景：
//
//	S1：100 件同时到（交互 10 / 茧 60 / 后台 30），槽位 4，观察窗 4 h。
//	S2：同 100 件 + **交互饱和涌入**（每 1 s 一件，单件 5 s ⇒ 需求 5 槽 > 容量 4 槽），
//	    持续到观察窗结束 —— 饿死只在这种"高档永不断流"的饱和态里发生。
//
// 服务时长取自设计稿实测口径（200 tok ≈ 11.4 s @17.6 t/s）：
// 交互 5 s（半个回合）· 茧 30 s（≈ 一次完整生成 28 s）· 后台 120 s（四倍生成量）。

import (
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"
)

const (
	simInteractiveSec = 5
	simCocoonSec      = 30
	simBatchSec       = 120
	simSlots          = 4
	simHorizon        = 4 * time.Hour
	// 长等参考线（只打印，不进判据）：等超过 10 分钟 = 21 次生成的排队。
	simLongWait = 600 * time.Second
)

func simDur(c Class) time.Duration {
	switch c {
	case ClassInteractive:
		return simInteractiveSec * time.Second
	case ClassBatch:
		return simBatchSec * time.Second
	default:
		return simCocoonSec * time.Second
	}
}

type simTask struct {
	key    string
	class  Class
	arrive time.Duration
	start  time.Duration
	wait   time.Duration
	done   bool
}

// simPickLegacy —— 复刻**现状**口径（master_scheduler.go:157 的 Less）：
// 只看 priority；同 priority 无 FIFO、无老化、无保留位。
func simPickLegacy(cands []int, tasks []*simTask) int {
	best := 0
	for i := 1; i < len(cands); i++ {
		a, b := tasks[cands[i]], tasks[cands[best]]
		if a.class.Weight() > b.class.Weight() ||
			(a.class.Weight() == b.class.Weight() && a.arrive < b.arrive) {
			best = i
		}
	}
	return best
}

// classStat —— 一档的读数。
//
// ★ 分母口径（复核抓出的第三处问题）：n 是**任务件数**，sum 只累计**已派发件**的等待。
// 旧版把 sum/n 当"均值"，于是全饿死档印出 avg=0.0 与 p95=3600 并存（0.0 是假的，
// 它把"从未开始等"当成了"等了 0 秒"）。现在两个分母分开印：
//
//	n/starved           —— 件数口径（含从未派发的件）
//	avg（=sum/disp）    —— **仅已派发件**；disp=0 时印 "—"，✗ 不印 0.0
//	p95Disp / p95All    —— 已派发件的 p95 / 含饿死件（按观察窗剩余计）的 p95
type classStat struct {
	n, disp, starved, longWait int
	sum, max                   time.Duration
	p95Disp, p95All            time.Duration
}

func (s *classStat) add(w time.Duration) {
	s.n++
	s.disp++
	s.sum += w
	if w > s.max {
		s.max = w
	}
	if w > simLongWait {
		s.longWait++
	}
}

// avg —— 已派发件的平均等待（disp=0 ⇒ false，调用方印 "—"）。
func (s *classStat) avg() (time.Duration, bool) {
	if s.disp == 0 {
		return 0, false
	}
	return s.sum / time.Duration(s.disp), true
}

// fmtDur —— 时长打印；不可用（无已派发件）⇒ "—"。
func fmtDur(d time.Duration, ok bool) string {
	if !ok {
		return "—"
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}

func p95(ds []time.Duration) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	sorted := append([]time.Duration(nil), ds...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	rank := (95*len(sorted) + 99) / 100 // 最近秩法
	if rank < 1 {
		rank = 1
	}
	if rank > len(sorted) {
		rank = len(sorted)
	}
	return sorted[rank-1]
}

type simResult struct {
	mode  string
	rows  map[Class]*classStat
	total int
}

func simPicker(mode string) *Picker {
	switch mode {
	case "legacy":
		return New(Config{AgingStep: -1, AgingCap: -1, ReserveN: -1})
	case "aging":
		return New(Config{ReserveN: -1})
	case "count":
		c := DefaultConfig()
		c.ReserveByCount = true
		return New(c)
	default: // full
		return New(DefaultConfig())
	}
}

func runSim(t *testing.T, mode string, plan []*simTask, slots int, horizon time.Duration) *simResult {
	t.Helper()
	p := simPicker(mode)
	base := time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)

	// ★ 每个策略在**全新的任务集**上跑（复核抓出的第一处问题：状态污染）。
	//   runSim 会改写 start/wait/done；旧版把同一批 *simTask 连跑 legacy→aging→count→full，
	//   下一策略里"本轮没派发到"的件带着上一策略的 done=true 与旧 wait 进入统计 ⇒
	//   读数变成混血（实测：full 的 cocoon 行整行是 count 行的复制，于是 full 实际
	//   一件茧都没派发却印出 starved=0，正好把 starved != 0 ⇒ Fatal 这条断言挡住）。
	//   这里按 plan 深拷一份，runSim 只碰自己的副本 —— 调用方传同一批 plan 也不会互相污染。
	tasks := make([]*simTask, len(plan))
	for i, t := range plan {
		cp := *t
		cp.start, cp.wait, cp.done = 0, 0, false
		tasks[i] = &cp
	}

	pending := make([]int, len(tasks))
	for i := range tasks {
		pending[i] = i
	}
	sort.SliceStable(pending, func(i, j int) bool { return tasks[pending[i]].arrive < tasks[pending[j]].arrive })

	// ★ 统计口径从"回读任务结构体"改成"跑的过程中自己记账"：doneOf/waitOf 是本轮运行
	//   自己的日志，✗ 不再从 *simTask 上回读 done/wait —— 那条回读路径正是状态污染的入口
	//   （上一策略留下的 done=true 会被当成本策略已派发，读数是混血的）。
	doneOf := make([]bool, len(tasks))
	waitOf := make([]time.Duration, len(tasks))

	var running []int
	var clock time.Duration
	dispatched := 0

	eligible := func() []int {
		out := make([]int, 0, len(pending))
		for _, i := range pending {
			if tasks[i].arrive <= clock {
				out = append(out, i)
			}
		}
		return out
	}

	for (dispatched < len(tasks) || len(running) > 0) && clock < horizon {
		for len(running) < slots {
			cands := eligible()
			if len(cands) == 0 {
				break
			}
			var chosen int
			if mode == "legacy" {
				chosen = cands[simPickLegacy(cands, tasks)]
			} else {
				items := make([]Item, len(cands))
				for k, i := range cands {
					items[k] = Item{Key: tasks[i].key, Class: tasks[i].class, Enqueued: base.Add(tasks[i].arrive)}
				}
				idx, _, _ := p.Pick(items, "", base.Add(clock), nil)
				chosen = cands[idx]
			}
			task := tasks[chosen]
			task.start = clock
			doneOf[chosen] = true
			waitOf[chosen] = clock - task.arrive
			if mode != "legacy" {
				p.NoteDispatched(task.class, simDur(task.class))
			}
			running = append(running, chosen)
			for k, i := range pending {
				if i == chosen {
					pending = append(pending[:k], pending[k+1:]...)
					break
				}
			}
			dispatched++
		}
		if len(running) == 0 {
			next := time.Duration(1 << 62)
			for _, i := range pending {
				if tasks[i].arrive < next {
					next = tasks[i].arrive
				}
			}
			clock = next
			continue
		}
		next := time.Duration(1 << 62)
		for _, i := range running {
			if end := tasks[i].start + simDur(tasks[i].class); end < next {
				next = end
			}
		}
		clock = next
		kept := running[:0]
		for _, i := range running {
			if tasks[i].start+simDur(tasks[i].class) > clock {
				kept = append(kept, i)
			}
		}
		running = kept
	}

	// ★ harness 自检（负控口）：plan 是调用方的数据，runSim 只许读它的 key/class/arrive。
	//   一旦有人把"共用同一批任务"的写法改回来，这里当场红 —— 污染不再能悄悄放行。
	for i, pt := range plan {
		if pt.done || pt.start != 0 || pt.wait != 0 {
			t.Fatalf("runSim 改写了调用方的任务集 plan[%d]=%s（done=%v start=%v wait=%v）—— "+
				"下一策略的读数会变成混血", i, pt.key, pt.done, pt.start, pt.wait)
		}
	}

	res := &simResult{mode: mode, rows: map[Class]*classStat{}, total: len(tasks)}
	// 两个分母分开收：waitsDisp 只装**已派发件**（均值的唯一合法分母），
	// waitsAll 另装饿死件（按"观察窗剩余"计），只用于 p95All 与 max。
	waitsDisp := map[Class][]time.Duration{}
	waitsAll := map[Class][]time.Duration{}
	for i, task := range tasks {
		if res.rows[task.class] == nil {
			res.rows[task.class] = &classStat{}
		}
		if !doneOf[i] {
			// 从未派发：等待按观察窗剩余计，并计入饿死（★ 不进 sum：它没有"已派发等待"）
			w := horizon - task.arrive
			res.rows[task.class].n++
			res.rows[task.class].starved++
			res.rows[task.class].longWait++
			if w > res.rows[task.class].max {
				res.rows[task.class].max = w
			}
			waitsAll[task.class] = append(waitsAll[task.class], w)
			continue
		}
		res.rows[task.class].add(waitOf[i])
		waitsDisp[task.class] = append(waitsDisp[task.class], waitOf[i])
		waitsAll[task.class] = append(waitsAll[task.class], waitOf[i])
	}
	for c, st := range res.rows {
		st.p95Disp = p95(waitsDisp[c])
		st.p95All = p95(waitsAll[c])
	}
	return res
}

func mkTasks(inter, cocoon, batch int) []*simTask {
	var out []*simTask
	add := func(c Class, n int, prefix string) {
		for i := 0; i < n; i++ {
			out = append(out, &simTask{key: fmt.Sprintf("%s-%02d", prefix, i+1), class: c})
		}
	}
	add(ClassInteractive, inter, "i")
	add(ClassCocoon, cocoon, "c")
	add(ClassBatch, batch, "b")
	return out
}

// dumpTable —— 一页读数。★ 均值分母只用已派发件；饿死件单列（✗ 不再用 avg=0.0 冒充）。
func dumpTable(t *testing.T, title string, res *simResult) {
	t.Helper()
	t.Logf("── %s ──", title)
	t.Logf("%-7s %-12s %5s %5s %8s %11s %11s %10s %10s %8s",
		"mode", "class", "n", "disp", "starved", "avg(disp)", "p95(disp)", "p95(all)", "max_wait", ">10min")
	for _, c := range []Class{ClassInteractive, ClassCocoon, ClassBatch} {
		st := res.rows[c]
		if st == nil {
			continue
		}
		avg, okAvg := st.avg()
		t.Logf("%-7s %-12s %5d %5d %8d %11s %11s %10s %10s %8d",
			res.mode, c.String(), st.n, st.disp, st.starved,
			fmtDur(avg, okAvg), fmtDur(st.p95Disp, st.disp > 0),
			fmtDur(st.p95All, st.n > 0), fmtDur(st.max, st.n > 0), st.longWait)
	}
}

// TestSimulation100 —— 题面指定的 100 件读数（四指标）。
func TestSimulation100(t *testing.T) {
	for _, mode := range []string{"legacy", "aging", "count", "full"} {
		res := runSim(t, mode, mkTasks(10, 60, 30), simSlots, simHorizon)
		dumpTable(t, fmt.Sprintf("S1 · 100 件（交互 10 / 茧 60 / 后台 30）· 槽位 %d · %s", simSlots, mode), res)
		if res.rows[ClassInteractive].n != 10 || res.rows[ClassCocoon].n != 60 || res.rows[ClassBatch].n != 30 {
			t.Fatalf("任务组成不对：%+v", res.rows)
		}
	}
}

// TestSimulationSustained —— 生长饱和场景：交互永不断流时，谁会被饿死。
// ★ 判据②在"整批任务"尺度上的复现：不是单件插队，而是 30 件后台里有多少件根本没被服务。
func TestSimulationSustained(t *testing.T) {
	base := mkTasks(10, 60, 30)
	var extra []*simTask
	for k := 0; k < 3600; k++ { // 每 1 s 一件，撑满整个观察窗
		extra = append(extra, &simTask{
			key:    fmt.Sprintf("x-%04d", k+1),
			class:  ClassInteractive,
			arrive: time.Duration(k+1) * time.Second,
		})
	}
	all := append(base, extra...)

	// 观察窗 = 饱和流持续时间：**在饱和态里量**，不是等流停了再看谁慢
	const s2Horizon = 3600 * time.Second
	var resLegacy, resFull, resCount *simResult
	for _, mode := range []string{"legacy", "aging", "count", "full"} {
		res := runSim(t, mode, all, simSlots, s2Horizon)
		dumpTable(t, fmt.Sprintf("S2 · 100 件 + 交互饱和涌入（共 %d 件）· %s", len(all), mode), res)
		switch mode {
		case "legacy":
			resLegacy = res
		case "count":
			resCount = res
		case "full":
			resFull = res
		}
	}

	// ① 基线必须真的饿死：否则场景没造对，读数没有说服力
	if got := resLegacy.rows[ClassBatch].starved; got != 30 {
		t.Fatalf("基线（纯优先序）下后台饿死 %d 件，期望 30（全饿死）", got)
	}
	if got := resLegacy.rows[ClassCocoon].starved; got != 60 {
		t.Fatalf("基线（纯优先序）下茧档饿死 %d 件，期望 60（全饿死）", got)
	}
	// ①.5 harness 自检：修好状态污染后，"full 的茧档 starved=0" 必须伴随**真的派发过**。
	// 旧 harness 在这里印的是 count 行的复制（full 实际 0 件茧），starved=0 是假的；
	// 有了这一条，那类污染当场红，而不是靠复核的人肉对拍。
	for _, c := range []Class{ClassCocoon, ClassBatch} {
		if got := resFull.rows[c].disp; got == 0 {
			t.Fatalf("full 策略一件 %s 都没派发 —— 读数不可信（harness 状态污染？）", c)
		}
	}
	// ② 本补丁必须把非交互两档全部救回来（在观察窗内全部派发出去）
	for _, c := range []Class{ClassCocoon, ClassBatch} {
		if got := resFull.rows[c].starved; got != 0 {
			t.Fatalf("保留位开着仍有 %d 件 %s 从未派发 —— 判据②不成立", got, c)
		}
	}
	// ③ 记账单位：同样"低档被保住了"，按容量记账必须比按次数记账对交互更友好
	if !(resFull.rows[ClassInteractive].p95All < resCount.rows[ClassInteractive].p95All) {
		t.Fatalf("按容量记账(full) 的交互 p95(all)=%s 没有优于按次数记账(count) 的 %s —— 记账单位这条结论不成立",
			resFull.rows[ClassInteractive].p95All, resCount.rows[ClassInteractive].p95All)
	}
	t.Logf("派发数：full 茧=%d 后台=%d（count 茧=%d 后台=%d）",
		resFull.rows[ClassCocoon].disp, resFull.rows[ClassBatch].disp,
		resCount.rows[ClassCocoon].disp, resCount.rows[ClassBatch].disp)
	t.Logf("后台饿死：legacy=%d count=%d full=%d；茧档饿死：legacy=%d count=%d full=%d；交互 p95(all)：legacy=%s count=%s full=%s",
		resLegacy.rows[ClassBatch].starved, resCount.rows[ClassBatch].starved, resFull.rows[ClassBatch].starved,
		resLegacy.rows[ClassCocoon].starved, resCount.rows[ClassCocoon].starved, resFull.rows[ClassCocoon].starved,
		resLegacy.rows[ClassInteractive].p95All, resCount.rows[ClassInteractive].p95All,
		resFull.rows[ClassInteractive].p95All)
	t.Logf("★ 读法：legacy 的交互 p95 最低，是因为它把低档全饿死了（那 90 件一件没服务）；" +
		"饱和态下任何保留位都要向交互借容量，比较只能同保护水平比 —— count vs full。")
}

// 确定性：同一批任务跑两遍，读数逐字相同（✗ 不许依赖 map 迭代序 / 时间戳 / 随机数）。
func TestSimulationDeterministic(t *testing.T) {
	fingerprint := func(r *simResult) string {
		var sb strings.Builder
		for _, c := range []Class{ClassInteractive, ClassCocoon, ClassBatch} {
			st := r.rows[c]
			fmt.Fprintf(&sb, "%s:%d:%d:%v:%v:%v:%d;", c, st.n, st.disp, st.sum, st.p95Disp, st.p95All, st.starved)
		}
		return sb.String()
	}
	a := fingerprint(runSim(t, "full", mkTasks(10, 60, 30), simSlots, simHorizon))
	b := fingerprint(runSim(t, "full", mkTasks(10, 60, 30), simSlots, simHorizon))
	if a != b {
		t.Fatalf("两次跑的读数不一致：\n%s\n%s", a, b)
	}
	t.Logf("确定性 OK：%s", a)
}
