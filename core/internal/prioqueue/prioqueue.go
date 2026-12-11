// Package prioqueue —— 虫茧 P1 优先权决策层（class 三档 · 老化 · 保留位 · 设备粘性）。
//
// ★ 本包**只做决策**：不碰盘、不加锁、不读环境、不 spawn。调用方每次派发把
// 「候选清单 + 当前设备 + 粘性表 + 当前时刻」整份传进来，拿回一个下标。
// 这样三件套可被单测逐条钉死，也能被 100 件模拟逐秒复现——判据不靠"看起来公平"。
//
// ── 一、三档与权重 ────────────────────────────────────────────────
//
//	interactive 200 > cocoon 120 > batch 60
//
// 两条可验的约束定死这三个数（不是审美）：
//
//	① 最小档差 60 ＞ 老化封顶 50 + 粘性加分 8 = 58 ⇒ 低档**在算术上**永远追不上高档；
//	② 权重只用于**同代比较**；长时间尺度上的实际配比由保留位决定，不由权重数值决定。
//
// ── 二、老化（Q-E：30 s）─────────────────────────────────────────
//
//	每等满 30 s +10 分，封顶 +50（5 格 / 150 s 饱和）。
//	饱和值：batch 118 < cocoon 新到 120；cocoon 178 < interactive 新到 200。
//	⇒ 「高优永远优先」不靠自觉，靠这两个不等式成立。Config.Check() 把不等式写成断言。
//
// ── 三、保留位（Q-E：N=4）· 记账单位是**槽位秒**，不是派发次数 ────────────
//
//	★ 这一条是**实测改出来的**，不是设计稿原文。设计稿写"每 4 轮至少放行 1 次"，
//	  按**派发次数**记账在混合负载下会把最高档压死：模拟（sim_test.go 的 count 档）
//	  里 5 s 的交互 × 3 次 = 15 s 容量，抵不上 1 次 120 s 的后台 ⇒ 后台名义只占"1/4 轮"
//	  却实际吃掉大半容量：交互 p95 变成 1762 s（按容量记账是 1327 s，少 25%；读数见 sim/readings.tsv 的 S2）。
//	  ⇒ 记账单位改为**槽位秒**：低档至少拿 1/N 的**容量**。
//
//	两本账（各按容量算）：
//	  lowDue   = servedLow   × N < servedAll    ⇒ 非交互整体服务时间份额 < 1/4
//	  batchDue = servedBatch × N < servedLow    ⇒ batch 在非交互池里的份额 < 1/4（反向保留位）
//	  cocoonDue= servedCocoon× N < servedLow    ⇒ cocoon 在非交互池里的份额 < 1/4（第二本反向账）
//	到期 + 存在等待 ≥ 30 s 的同档件 ⇒ 本轮强制放行其中**等最久**的那一件。
//
//	★ 份额是**累计**的，所以超额服务那侧必须设上限（CreditCapFactor）：否则"先跑三天
//	  批量、再切交互"的形态变化会让历史替现在做决定（低档几小时不被放行）。
//	  上限 = 一件**该档自己的**最长名义时长 ×(N−1)/N ⇒ 欠账被夹在该档的 −(N−1)/N×d 处。
//
//	★ batchDue 单列一本账是必要的：只记 lowDue 的话，cocoon 每派一件都在喂 lowDue，
//	  batch 的债永远被清零 ⇒ cocoon 洪水下 batch 永远等不到保留轮（设计 缺漏 #7 的反面）。
//
//	★ cocoonDue 同样必须单列，而且**夹逼必须按档独立**——这是复核里 400 轮实测抓出来的：
//	  只用 lowDue/batchDue 两本账时，batch（120 s）每派一件把 owedLow 打到 −90 s 的池级
//	  上限，owedBatch 也在同一次派发里被同样打满；两本账于是**同步归零**（每 72 轮一件），
//	  BatchDue 每次都比 LowDue 先判 ⇒ batch 吃掉全部保留轮，cocoon **0 件**（400 轮实测：
//	  inter 394 / batch 6 / cocoon 0）。夹逼按档独立后，cocoon 的信用上限是自己的
//	  (N−1)/N×30 s = 22.5 s，18 轮就重新到期，不必等 batch 那 72 轮。
//
//	★ 多档同时到期时**不许用固定优先级裁决**：否则被排在后面的那一档就是新的饿死档
//	  （同一批实测的教训——把 cocoon 直接插在 BatchDue 前面，batch 就变成 0 件）。
//	  裁决用轮转：谁最久没吃保留轮谁先，同序再按 low→cocoon→batch 的固定次序（确定性）。
//
//	★ 正债同样必须有上限（**2026-10-27 修的就是这一侧**）：债是累计的，"缺席"会被记成"透支"。
//	  茧独吞 30 h ⇒ owedBatch 涨到 7h30m（30 h ÷ N，谁也拦不住）；此时来一件 batch，
//	  BatchDue 连续为真 **300 轮**（7h30m ÷ (120 s − 30 s)），300 次派发里交互一件都拿不到。
//	  那不是"batch 被亏待"，是**30 h 前那批容量早就不存在了，却还在被兑现**。
//	  上限推导：本档吃一轮保留轮后本档债净减 (N−1)/N×d ⇒ "吃一轮就归零"要求上限 ≤ (N−1)/N×d
//	  （= 负侧信用上限，正负对称：|债| ≤ (N−1)/N×d）。缺省 R=1 ⇒ batch 1m30s / cocoon 22.5s /
//	  池级 22.5s（池级闸可能挑中小件，按小件算）。被剪掉的部分**不静默丢**：累计进
//	  Truncated()，每次截断落一条 DebtCapEvent（见 CapLine()）。
//
// ── 四、设备粘性 ─────────────────────────────────────────────────
//
//	命中同一设备 +8（**不命中不加分、也不扣分**）。8 < 档差−老化封顶 = 10 ⇒ 粘性也不能跨档翻转。
//	粘性表带 TTL（缺省 300 s）：设备挂了不许把人永久绑在死设备上。
//	单设备时调用方传 device="" ⇒ 全程零加分、零惩罚（不退化成隐式惩罚）。
package prioqueue

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/shared/prio"
)

// Class —— 任务档位。
//
// ★ 零值必须是 ClassCocoon：Q-F 定案「无 class ⇒ cocoon」。零值即缺省档，意味着
// 老件、手搓结构体、解析失败三条路**天然**落到中间档，不需要在每个调用点补一次判断。
type Class uint8

const (
	ClassCocoon      Class = iota // 0 —— 中间档，也是零值/缺省档（Q-F）
	ClassBatch                    // 1 —— 最低档（后台批量）
	ClassInteractive              // 2 —— 最高档（有人在等）
)

// String —— 稳定字面量（落盘/日志/CLI 显示都用它，✗ 不用 iota 序号）。
func (c Class) String() string {
	switch c {
	case ClassInteractive:
		return "interactive"
	case ClassBatch:
		return "batch"
	default:
		return "cocoon"
	}
}

// 三档权重（依据见文件头 §一）。
//
// ★ 数值真源在 shared/prio（子端等待队列读**同一份**）：两端各写一套数必然漂成两套
//
//	（与 shared/protocol 同一个理由）。这里只做别名，同口径由 shared_parity_test.go 钉住。
const (
	WeightInteractive = prio.WeightInteractive
	WeightCocoon      = prio.WeightCocoon
	WeightBatch       = prio.WeightBatch
)

// Weight —— 档位基础分。未知值走 default ⇒ cocoon（与零值口径一致）。
func (c Class) Weight() int {
	switch c {
	case ClassInteractive:
		return WeightInteractive
	case ClassBatch:
		return WeightBatch
	default:
		return WeightCocoon
	}
}

// ParseClass —— 严格解析（契约/CLI 入参用：写错必须拒，✗ 不许静默降档）。
// 空串 ⇒ cocoon（无 class 的合法形态）。
func ParseClass(s string) (Class, error) {
	// 解析真源 shared/prio（子端入站面读同一份）：本函数只把它的三档映射回本地类型。
	c, err := prio.Parse(s)
	if err != nil {
		return ClassCocoon, err // 错误文案也同一句（32 bit 对比：见 shared_parity_test.go）
	}
	switch c {
	case prio.Interactive:
		return ClassInteractive, nil
	case prio.Batch:
		return ClassBatch, nil
	default:
		return ClassCocoon, nil
	}
}

// ClassOrDefault —— 宽松解析（存量件/老盘数据用：不认识就按 Q-F 落中间档，绝不 panic）。
func ClassOrDefault(s string) Class {
	c, err := ParseClass(s)
	if err != nil {
		return ClassCocoon
	}
	return c
}

// ErrClassImmutable —— 请求把档位**升**到比冻结值更高（或给了不认识的值）。
// 规则只有一处实现（AuthorizeRequest），api 与 cocoon 都问它 —— 两处各写一遍必然写歪一处。
var ErrClassImmutable = errors.New("class 已冻结，运行期不可自升")

// AuthorizeRequest —— 一次档位请求的判定：frozen = 定档时冻结的值（空 ⇒ cocoon），
// request = 本次想要的值（空 ⇒ 沿用冻结值）。允许持平或自降；升档一律拒。
func AuthorizeRequest(frozen, request string) (Class, error) {
	fz := ClassOrDefault(frozen)
	if strings.TrimSpace(request) == "" {
		return fz, nil
	}
	rq, err := ParseClass(request)
	if err != nil {
		return fz, fmt.Errorf("%w（请求值不认识：%v）", ErrClassImmutable, err)
	}
	if rq.Weight() > fz.Weight() {
		return fz, fmt.Errorf("%w：冻结档 %s，请求 %s", ErrClassImmutable, fz, rq)
	}
	return rq, nil
}

// ── 配置 ───────────────────────────────────────────────────────────

const (
	// AgingUnitDefault —— 老化步长的时间单位（Q-E 定案 30 s）。
	AgingUnitDefault = 30 * time.Second
	// AgingStepDefault —— 每满一个单位加多少分。
	AgingStepDefault = 10
	// AgingCapDefault —— 老化封顶（5 格 · 150 s 饱和）。★ 必须 + 粘性加分 < 最小档差。
	AgingCapDefault = 50
	// ReserveNDefault —— 保留位（Q-E 定案 4：低档至少拿 1/4 容量）。
	ReserveNDefault = 4
	// ReserveMinWaitDefault —— 保留位只救"真的等久了"的件（< 30 s 的不占保留轮，
	// 否则刚入队 1 s 的 batch 会把保留轮空转掉，交互反被它挤）。
	ReserveMinWaitDefault = 30 * time.Second
	// CreditCapFactorDefault —— 份额账里"超额服务"的**信用上限**（单位 = 一件最长名义时长）。
	//
	// ★ 为什么需要上限：份额是**累计**的。系统若先跑了三天后台批量（低档份额≈1），
	//   然后白天切成交互为主，"累计份额"要很久才降到 1/N 以下 ⇒ 那几小时里保留位
	//   **一次都不触发**，低档照样饿死（负载形态一变，"历史"替"现在"做决定）。
	//   上限取「一件最长名义时长 × (N−1)/N」（= 90 s 量级的信用）⇒ 欠账最多被抹到
	//   −90 s，交互要以 1/N 的速率还 360 s 才会重新欠账 ⇒ 形态切换后最坏 ~6 分钟
	//   一定重新起保。（这一条同 CFS 的 min_vruntime 夹逼：不许凭陈旧功劳长期免账。）
	CreditCapFactorDefault = 1
	// PositiveCapRoundsDefault —— 正债上限折成"最多能连吃几轮保留轮"（R，缺省 1）。
	// 上限 = R × (N−1)/N × d（d = 该档名义时长；池级按非交互里最小的那档算）。推导见文件头 §三。
	PositiveCapRoundsDefault = 1
	// AffinityBonusDefault —— 粘性命中加分（**没有负分**）。
	//
	// ★ 8 不是随手取的小数：粘性必须 < 档差−老化封顶 = 60−50 = 10，否则
	//   「老化的 batch 命中粘性」(60+50+8=118) 会逼近「刚到的 cocoon」(120)，再调大一点
	//   就翻档。取 8 留 2 分余量，且足以在多设备等分时稳定破平局
	//   （粘性本来就是**同档内的偏置**，不是跨档杠杆）。
	AffinityBonusDefault = 8
	// AffinityTTLDefault —— 粘性有效期。
	AffinityTTLDefault = 300 * time.Second
)

// 名义服务时长（只用于**容量记账**，不是排队时长承诺）。取自设计稿 §3 实测口径：
// 200 tok ≈ 11.4 s @17.6 t/s ⇒ 一次完整生成 ≈ 28 s（茧档取 30 s）；后台按四倍生成量记 120 s。
// 调用方若知道真实耗时，把它传给 NoteDispatched 覆盖名义值即可。
const (
	NominalInteractiveDefault = 5 * time.Second
	NominalCocoonDefault      = 30 * time.Second
	NominalBatchDefault       = 120 * time.Second
)

// Config —— 旋钮全在这一处。零值 ⇒ 全缺省。
type Config struct {
	AgingUnit       time.Duration
	AgingStep       int
	AgingCap        int
	ReserveN        int
	ReserveMinWait  time.Duration
	CreditCapFactor int
	// PositiveCapRounds —— 正债上限折成"最多能连吃几轮保留轮"（R）。缺省 1；负值 = 显式关闭
	// （仅消融/对照实验：证明封顶是承重的，生产不许关）。
	//
	// ★ 正债为什么要封顶：债是累计的，缺席会被记成透支。茧独吞 30 h 时 owedBatch 一路涨到
	//   7h30m，此时来一件 batch，BatchDue 连续为真 300 轮（每轮净还 (N−1)/N×120s=90s）——
	//   "保留轮只吃一次"在那 300 轮里失效，交互一件都拿不到。
	//   R=1 的依据：本档吃一轮保留轮后本档债净减 (N−1)/N×d ⇒ 上限取 (N−1)/N×d 时
	//   "吃一轮就归零"，与负侧信用上限**同值反号**（|债| ≤ (N−1)/N×d 一条不变量管两头）。
	PositiveCapRounds int
	AffinityBonus     int
	AffinityTTL       time.Duration

	// ReserveByCount —— true ⇒ 保留位按**派发次数**记账（设计稿字面口径，仅对照实验用）；
	// false（缺省）⇒ 按**槽位秒**记账。生产不要开（读数见包注释 §三）。
	ReserveByCount bool

	// ReserveOff —— 显式关闭保留位（`ZERG_QUEUE_RESERVE_N=0`）。三本债照记（读数面一字不变），
	// 但三个 Due 闸恒为 false ⇒ 派发只走分数面。缺省 false。
	ReserveOff bool

	NominalInteractive time.Duration
	NominalCocoon      time.Duration
	NominalBatch       time.Duration
}

// DefaultConfig —— 缺省配置（= Q-E 定案值 + 实测修正的记账单位）。
func DefaultConfig() Config {
	return Config{
		AgingUnit:          AgingUnitDefault,
		AgingStep:          AgingStepDefault,
		AgingCap:           AgingCapDefault,
		ReserveN:           ReserveNDefault,
		ReserveMinWait:     ReserveMinWaitDefault,
		CreditCapFactor:    CreditCapFactorDefault,
		PositiveCapRounds:  PositiveCapRoundsDefault,
		AffinityBonus:      AffinityBonusDefault,
		AffinityTTL:        AffinityTTLDefault,
		NominalInteractive: NominalInteractiveDefault,
		NominalCocoon:      NominalCocoonDefault,
		NominalBatch:       NominalBatchDefault,
	}
}

// normalized —— 零值补缺省；负值 = 显式关闭（ReserveN/AgingStep/AgingCap 用 -1 关）。
func (c Config) normalized() Config {
	d := DefaultConfig()
	if c.AgingUnit == 0 {
		c.AgingUnit = d.AgingUnit
	}
	if c.AgingStep == 0 {
		c.AgingStep = d.AgingStep
	}
	if c.AgingCap == 0 {
		c.AgingCap = d.AgingCap
	}
	if c.ReserveN == 0 {
		c.ReserveN = d.ReserveN
	}
	if c.ReserveMinWait == 0 {
		c.ReserveMinWait = d.ReserveMinWait
	}
	if c.CreditCapFactor == 0 {
		c.CreditCapFactor = d.CreditCapFactor
	}
	if c.PositiveCapRounds == 0 {
		c.PositiveCapRounds = d.PositiveCapRounds
	}
	if c.AffinityBonus == 0 {
		c.AffinityBonus = d.AffinityBonus
	}
	if c.AffinityTTL == 0 {
		c.AffinityTTL = d.AffinityTTL
	}
	if c.NominalInteractive <= 0 {
		c.NominalInteractive = d.NominalInteractive
	}
	if c.NominalCocoon <= 0 {
		c.NominalCocoon = d.NominalCocoon
	}
	if c.NominalBatch <= 0 {
		c.NominalBatch = d.NominalBatch
	}
	return c
}

// Nominal —— 某档的名义服务时长（容量记账用）。
func (c Config) Nominal(cl Class) time.Duration {
	c = c.normalized()
	switch cl {
	case ClassInteractive:
		return c.NominalInteractive
	case ClassBatch:
		return c.NominalBatch
	default:
		return c.NominalCocoon
	}
}

// Check —— 配置不变量自检（**判据①的算术前提**）。改数值改坏了，这里先红。
func (c Config) Check() error {
	c = c.normalized()
	minGap := WeightCocoon - WeightBatch
	if g := WeightInteractive - WeightCocoon; g < minGap {
		minGap = g
	}
	aging, aff := c.AgingCap, c.AffinityBonus
	if aging < 0 {
		aging = 0
	}
	if aff < 0 {
		aff = 0
	}
	if aging+aff >= minGap {
		return fmt.Errorf("老化封顶(%d)+粘性加分(%d)=%d 必须 < 最小档差(%d)，否则低档会翻到高档前面（判据①被破坏）",
			aging, aff, aging+aff, minGap)
	}
	if c.AgingCap > 0 && c.AgingStep > 0 && c.AgingCap < c.AgingStep {
		return fmt.Errorf("老化封顶(%d) < 单步(%d)：老化要么无效要么只生效半格", c.AgingCap, c.AgingStep)
	}
	if c.CreditCapFactor < 0 {
		return fmt.Errorf("信用上限因子不得为负（0 = 不设上限）")
	}
	if c.PositiveCapRounds < -1 {
		return fmt.Errorf("PositiveCapRounds 只接受 -1（显式关闭，仅消融）或 ≥1，收到 %d", c.PositiveCapRounds)
	}
	if c.PositiveCapRounds > 0 && c.ReserveN <= 0 {
		return fmt.Errorf("正债上限要靠 ReserveN 折算（R×(N−1)/N×d），ReserveN=%d 时无意义", c.ReserveN)
	}
	if c.ReserveN < 0 || c.ReserveMinWait < 0 || c.AffinityTTL < 0 {
		return fmt.Errorf("保留位/粘性 TTL 不得为负数（要关闭请显式说明，别用负值糊）")
	}
	return nil
}

// ── 粘性表 ────────────────────────────────────────────────────────

// StickyBind —— 一次绑定（设备 + 时刻）。
type StickyBind struct {
	Device string
	At     time.Time
}

// Sticky —— 粘性键（茧 id）→ 设备的表。★ 只在**转发成功**的那条路径上回写
// （设计 §1.2 同口径：失败不写绑定，否则一次故障就把人永久绑到坏设备上）。
type Sticky map[string]StickyBind

// Bind —— 记录/覆盖绑定。
func (s Sticky) Bind(key, device string, now time.Time) {
	if s == nil || key == "" || device == "" {
		return
	}
	s[key] = StickyBind{Device: device, At: now}
}

// Lookup —— 取有效绑定的设备；过期或不存在 ⇒ false。ttl <= 0 ⇒ 永不过期。
func (s Sticky) Lookup(key string, now time.Time, ttl time.Duration) (string, bool) {
	if s == nil || key == "" {
		return "", false
	}
	b, ok := s[key]
	if !ok || b.Device == "" {
		return "", false
	}
	if ttl > 0 && now.Sub(b.At) > ttl {
		return "", false
	}
	return b.Device, true
}

// ── 候选与决策器 ────────────────────────────────────────────────────

// Item —— 一件候选（调用方从自己的队列投影出来）。
type Item struct {
	Key      string    // 唯一键（任务 id）——只用于同分时的确定性 tiebreak
	Class    Class     // 档位
	Enqueued time.Time // 入队时刻（老化量的唯一来源；零值 ⇒ 不老化）
	Sticky   string    // 粘性键（茧 id）；空 = 无粘性（单设备/普通任务）
	Slice    string    // 片 id（同 slice 保留位用）；空 = 不参与上限（普通任务）
	// Priority —— 任务自带优先级（★ 2026-11-18 起参与得分）。
	// 之前只算 Class.Weight + 老化，Task.Priority 完全没进 Picker ⇒ `--priority 110` 也排不到前面，
	// `task move --to top` 同样无效（GAP-20261118-01 的根因）。
	Priority int
}

// 决策原因（调用方拿它写审计/日志，✗ 不要自己再猜一遍）。
const (
	ReasonScore          = "score"           // 按分数（权重+老化+粘性）选出
	ReasonReserved       = "reserved"        // 正向保留位：非交互件强制放行（防交互洪水）
	ReasonReservedBatch  = "reserved_batch"  // 反向保留位：batch 强制放行（防 cocoon 洪水）
	ReasonReservedCocoon = "reserved_cocoon" // 第二本反向账：cocoon 强制放行（防 batch 洪水）
	// ReasonOnceOnlyEmpty —— `sched once --only` 名单还在、但名单成员一条都不满足候选条件。
	// ✗ 不许再拿 ReasonScore 冒充（实测：名单失效时日志写「原因=score」，看着像正常挑不出人）。
	ReasonOnceOnlyEmpty = "once_only_empty"
)

// Picker —— 有状态的决策器。状态只有「三本容量账 + 三本次数账（对照用）+ 一次保留轮轮转序」。
// 并发安全由调用方保证（api.MasterScheduler 在 s.mu 里用）。
type Picker struct {
	cfg Config

	// 容量账（槽位秒 · 缺省记账口径）—— 只作读数（Shares/Noted），不参与判定
	servedLow    time.Duration // 非交互件吃掉的服务时间
	servedCocoon time.Duration // cocoon 吃掉的服务时间（low 的子集）
	servedBatch  time.Duration // batch 吃掉的服务时间（low 的子集）
	servedAll    time.Duration // 全部吃掉的服务时间

	// 三本**债**（判定的唯一依据）：正 = 该档被欠服务；负 = 该档刚超额服务过。
	owedLow    time.Duration // 非交互整体：欠多少（servedAll/N − servedLow 的增量形式）
	owedCocoon time.Duration // cocoon 在非交互池里：欠多少
	owedBatch  time.Duration // batch 在非交互池里：欠多少
	// creditCap* —— 负侧（超额服务信用）的上限；0 = 不设上限（对照实验用）
	// ★ 三档各自的上限，✗ 不许共用一个（共用 ⇒ 两本债同步归零 ⇒ 先判的那档独吞保留轮）
	creditCapLow    time.Duration
	creditCapCocoon time.Duration
	creditCapBatch  time.Duration

	// debtCap* —— **正侧**（拖欠）上限；0 = 不封顶（仅消融）。★ 与负侧同值反号：
	// 负侧防"凭陈旧功劳免账"，正侧防"凭陈旧缺席透支"，一条不变量 |债| ≤ (N−1)/N×d 管两头。
	debtCapLow    time.Duration
	debtCapCocoon time.Duration
	debtCapBatch  time.Duration

	// clip* —— 累计被正债上限剪掉的量（★ 剪掉 ≠ 没发生：审计要能看见，✗ 不许静默丢）
	clipLow    time.Duration
	clipCocoon time.Duration
	clipBatch  time.Duration
	clipEvents []DebtCapEvent // 最近 debtCapEventKeep 次截断（累计值另在 clip* 里）
	clipSeq    int64

	// 次数账（仅 ReserveByCount=true 时用：设计稿字面口径，对照实验）
	countLow    int
	countCocoon int
	countBatch  int
	countAll    int

	// 保留轮轮转：多档同时到期时，谁最久没吃保留轮谁先（✗ 不许固定优先级裁决）
	reserveSeq  int64
	lastReserve map[Class]int64
}

// New —— 造决策器（零值配置 ⇒ 缺省）。
func New(cfg Config) *Picker {
	c := cfg.normalized()
	p := &Picker{cfg: c, lastReserve: map[Class]int64{}}
	if c.CreditCapFactor > 0 && c.ReserveN > 0 {
		// (N−1)/N 是"一件该档自己的件超额服务后，该档能被免账的份额"。
		// ★ 按档各算一份：batch 是 90 s、cocoon 是 22.5 s。共用一个（取最大者）会让
		//   小件的账被大件的上限拖住 ⇒ 两本债同步归零 ⇒ 先判的那档独吞全部保留轮。
		capOf := func(d time.Duration) time.Duration {
			return time.Duration(c.CreditCapFactor) * time.Duration(c.ReserveN-1) * d / time.Duration(c.ReserveN)
		}
		maxNominal := c.Nominal(ClassBatch)
		if n := c.Nominal(ClassCocoon); n > maxNominal {
			maxNominal = n
		}
		p.creditCapLow = capOf(maxNominal)
		p.creditCapCocoon = capOf(c.Nominal(ClassCocoon))
		p.creditCapBatch = capOf(c.Nominal(ClassBatch))
	}
	if c.PositiveCapRounds > 0 && c.ReserveN > 0 {
		// 正侧上限 = R × (N−1)/N × d。★ 池级闸可能挑中**非交互里最小的那档**（30 s 的茧），
		// 按 batch 的 120 s 折算会让池级债够买 4 轮 ⇒ 必须按小件算，否则"只吃一轮"又漏一处。
		rounds := time.Duration(c.PositiveCapRounds)
		posOf := func(d time.Duration) time.Duration {
			return rounds * time.Duration(c.ReserveN-1) * d / time.Duration(c.ReserveN)
		}
		minLow := c.Nominal(ClassCocoon)
		if n := c.Nominal(ClassBatch); n < minLow {
			minLow = n
		}
		p.debtCapLow = posOf(minLow)
		p.debtCapCocoon = posOf(c.Nominal(ClassCocoon))
		p.debtCapBatch = posOf(c.Nominal(ClassBatch))
	}
	return p
}

// DebtCapEvent —— 一次正债截断的**可读记录**（✗ 不许静默丢：上限剪掉多少要留痕）。
type DebtCapEvent struct {
	Seq     int64         // 单调序号（跨 Reset 归零）
	Acct    string        // "low" / "cocoon" / "batch"
	Class   Class         // 档身份（池级账用 classPool）
	Owed    time.Duration // 截断前的债（正数）
	Cap     time.Duration // 本次生效的上限
	Clipped time.Duration // 本次剪掉多少
}

// String —— 一行可读（日志/自检直接印它）。
func (e DebtCapEvent) String() string {
	return fmt.Sprintf("#%d 正债截断 acct=%s：债 %v > 上限 %v ⇒ 剪掉 %v", e.Seq, e.Acct, e.Owed, e.Cap, e.Clipped)
}

// debtCapEventKeep —— 事件环形缓冲长度（累计量另有 clip* 三列，不靠它算账）。
const debtCapEventKeep = 16

// Config —— 现值（只读快照，供审计/自检打印）。
func (p *Picker) Config() Config { return p.cfg }

// AgingScore —— 老化加分（纯函数，便于把曲线单独印出来）。
func (p *Picker) AgingScore(waited time.Duration) int {
	if waited <= 0 || p.cfg.AgingUnit <= 0 || p.cfg.AgingStep <= 0 || p.cfg.AgingCap <= 0 {
		return 0
	}
	steps := int(waited / p.cfg.AgingUnit)
	if steps <= 0 {
		return 0
	}
	bonus := steps * p.cfg.AgingStep
	if bonus > p.cfg.AgingCap {
		bonus = p.cfg.AgingCap
	}
	return bonus
}

// scoreParts —— 得分的三项拆解（解释面与判定**同源**：Score 只把它们相加）。
func (p *Picker) scoreParts(it Item, device string, now time.Time, sticky Sticky) (base, aging, aff int) {
	base = it.Class.Weight() + it.Priority
	if !it.Enqueued.IsZero() {
		if w := now.Sub(it.Enqueued); w > 0 {
			aging = p.AgingScore(w)
		}
	}
	if device != "" && it.Sticky != "" && p.cfg.AffinityBonus > 0 {
		if d, ok := sticky.Lookup(it.Sticky, now, p.cfg.AffinityTTL); ok && d == device {
			aff = p.cfg.AffinityBonus
		}
	}
	return base, aging, aff
}

// Score —— 单件得分 = 档位权重 + 老化(+封顶) + 粘性命中。
func (p *Picker) Score(it Item, device string, now time.Time, sticky Sticky) int {
	b, a, s := p.scoreParts(it, device, now, sticky)
	return b + a + s
}

// LowDue —— 非交互整体是否被欠服务（债 > 0）。判定逻辑只有这一处（读数面/测试都问它）。
func (p *Picker) LowDue() bool {
	if p.cfg.ReserveOff || p.cfg.ReserveN <= 0 {
		return false
	}
	if p.cfg.ReserveByCount {
		return p.countLow*p.cfg.ReserveN < p.countAll
	}
	return p.owedLow > 0
}

// BatchDue —— batch 在**非交互池**里是否被欠服务（反向保留位）。
func (p *Picker) BatchDue() bool {
	if p.cfg.ReserveOff || p.cfg.ReserveN <= 0 {
		return false
	}
	if p.cfg.ReserveByCount {
		return p.countBatch*p.cfg.ReserveN < p.countLow
	}
	return p.owedBatch > 0
}

// CocoonDue —— cocoon 在**非交互池**里是否被欠服务（第二本反向保留位）。
//
// ★ 没有这一本账时，cocoon 只能靠 LowDue 分到轮次；而 batch 每派一件就把 owedLow
//
//	打到池级信用上限，两次派发之间的 72 轮里 LowDue 与 BatchDue 同时归零、
//	BatchDue 又先判 ⇒ cocoon 一件都拿不到（400 轮实测 0 件）。
func (p *Picker) CocoonDue() bool {
	if p.cfg.ReserveOff || p.cfg.ReserveN <= 0 {
		return false
	}
	if p.cfg.ReserveByCount {
		return p.countCocoon*p.cfg.ReserveN < p.countLow
	}
	return p.owedCocoon > 0
}

// Pick —— 从候选里选一件。返回下标 + 原因；空候选 ⇒ (-1,"",false)。
//
// 顺序：
//  1. 保留轮：三个闸（反向 batch / 反向 cocoon / 正向低档池）里**到期且真有等够
//     ReserveMinWait 的候选**的那些，按轮转裁决（最久没吃保留轮者先，同序 low→cocoon→batch）
//     ⇒ 放行该闸下等最久的一件；
//  2. 否则按得分取最高；同分取先入队者，再同分取 Key 字典序（确定性，便于复现读数）。
//
// ★ 保留位是**地板不是围墙**：只有在低档份额掉到 1/N 以下才吃一次派发；份额健康时
// 交互永远走第 2 步胜出（判据③）。而且到期也只吃**一次**，不会连吃。
//
// ★ 三个闸不许用固定优先级裁决：两本债在"一次大件派发后"会同步归零，固定顺序等于
//
//	"排在后面的那档永久饿死"（实测：cocoon 0 / batch 0 各是一种顺序的结果）。
func (p *Picker) Pick(cands []Item, device string, now time.Time, sticky Sticky) (int, string, bool) {
	d, ok := p.Decide(cands, device, now, sticky)
	if !ok {
		return -1, "", false
	}
	return d.Index, d.Reason, true
}

// Decide —— Pick 的**带解释版**（Pick 只是它的薄封装：判定与解释在同一趟算出，
// ✗ 不许日志那边再算一遍 —— 两份算法一旦漂移，日志会"解释一个没被选中的件"）。
func (p *Picker) Decide(cands []Item, device string, now time.Time, sticky Sticky) (Decision, bool) {
	if len(cands) == 0 {
		return Decision{Index: -1}, false
	}
	lines := make([]RankLine, len(cands))
	for i := range cands {
		var w time.Duration
		if !cands[i].Enqueued.IsZero() {
			if d := now.Sub(cands[i].Enqueued); d > 0 {
				w = d
			}
		}
		b, a, aff := p.scoreParts(cands[i], device, now, sticky)
		lines[i] = RankLine{Index: i, Key: cands[i].Key, Class: cands[i].Class, Slice: cands[i].Slice,
			Wait: w, Base: b, Aging: a, Sticky: aff, Total: b + a + aff}
	}
	// 分数面最优（tie-break 与旧 Pick 逐字相同：先入队者，再 Key 字典序）。
	best := 0
	for i := 1; i < len(cands); i++ {
		if lines[i].Total > lines[best].Total ||
			(lines[i].Total == lines[best].Total && less(cands[i], cands[best])) {
			best = i
		}
	}
	ranked := append([]RankLine(nil), lines...)
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].Total != ranked[j].Total {
			return ranked[i].Total > ranked[j].Total
		}
		return less(cands[ranked[i].Index], cands[ranked[j].Index])
	})
	d := Decision{Index: best, Reason: ReasonScore, Winner: lines[best], Ranked: ranked}
	if idx, reason := p.reservePick(cands, now); idx >= 0 {
		d.Index, d.Reason, d.Winner = idx, reason, lines[idx]
		d.Note = fmt.Sprintf("保留位到期（%s）⇒ 先于分数放行本档等最久的 %s；分数面本会选 %s（%d 分）",
			reason, lines[idx].Wait.Round(time.Second), lines[best].Key, lines[best].Total)
	}
	return d, true
}

// reserveClaim —— 一个到期且真能放行的保留闸。
type reserveClaim struct {
	idx    int    // 该闸下最适合放行的候选下标
	class  Class  // 裁决用的档身份（low = ClassInteractive 之外的两档混池 ⇒ 用 ClassCocoon 之外的序号 0 表示池）
	reason string // 原因串
	order  int    // 同序裁决次序（确定性）
}

// reservePick —— 保留轮裁决（三闸轮转）。没有任何闸能放行 ⇒ (-1,"")。
func (p *Picker) reservePick(cands []Item, now time.Time) (int, string) {
	if p.lastReserve == nil { // 手工构造的 Picker（零值）也要能走：写 nil map 会 panic
		p.lastReserve = map[Class]int64{}
	}
	var claims []reserveClaim
	if p.LowDue() {
		if idx := longestLow(cands, now, p.cfg.ReserveMinWait); idx >= 0 {
			// 池级闸的档身份：用 Class(255) 这种"池"哨兵值，避免和 cocoon/batch 的轮转槽撞上
			claims = append(claims, reserveClaim{idx: idx, class: classPool, reason: ReasonReserved, order: 0})
		}
	}
	if p.CocoonDue() {
		if idx := longestOfClass(cands, now, p.cfg.ReserveMinWait, ClassCocoon); idx >= 0 {
			claims = append(claims, reserveClaim{idx: idx, class: ClassCocoon, reason: ReasonReservedCocoon, order: 1})
		}
	}
	if p.BatchDue() {
		if idx := longestOfClass(cands, now, p.cfg.ReserveMinWait, ClassBatch); idx >= 0 {
			claims = append(claims, reserveClaim{idx: idx, class: ClassBatch, reason: ReasonReservedBatch, order: 2})
		}
	}
	if len(claims) == 0 {
		return -1, ""
	}
	best := claims[0]
	for _, c := range claims[1:] {
		lastBest, seenBest := p.lastReserve[best.class]
		lastC, seenC := p.lastReserve[c.class]
		switch {
		case seenBest != seenC: // 从没吃过保留轮的优先
			if !seenBest {
				continue
			}
			best = c
			continue
		case !seenBest && !seenC:
			// 都没吃过 ⇒ 按固定次序（确定性）
		case lastC < lastBest:
			best = c
			continue
		case lastC > lastBest:
			continue
		}
		if c.order < best.order {
			best = c
		}
	}
	p.reserveSeq++
	p.lastReserve[best.class] = p.reserveSeq
	return best.idx, best.reason
}

// classPool —— 池级保留闸的"档身份"哨兵（只用于轮转记账，✗ 不是任务档位）。
const classPool Class = 255

// NoteDispatched —— 派发一件后回报。dur <= 0 ⇒ 用该档名义时长（容量记账）。
//
// 三本账的清算口径不同（这是两本反向保留位能同时成立的全部原因）：
//
//	交互件：servedAll +；三本债都只增加（它没喂任何人）
//	cocoon：servedAll + / servedLow + / servedCocoon +；servedBatch 不加（batch 仍然饿着）
//	batch ：servedAll + / servedLow + / servedBatch +；servedCocoon 不加（cocoon 仍然饿着）
func (p *Picker) NoteDispatched(c Class, dur time.Duration) {
	if dur <= 0 {
		dur = p.cfg.Nominal(c)
	}
	p.servedAll += dur
	p.countAll++
	// 债的增量形式：每派一件，三本账各"欠" d/N；实际服务那一档再从中扣回 d。
	share := dur / time.Duration(maxInt(p.cfg.ReserveN, 1))
	p.owedLow += share
	p.owedCocoon += share
	p.owedBatch += share
	switch c {
	case ClassInteractive:
		// 交互件不服务任何低档 ⇒ 三本债都只增加
	case ClassBatch:
		p.servedLow += dur
		p.servedBatch += dur
		p.countLow++
		p.countBatch++
		p.owedLow -= dur
		p.owedBatch -= dur
	default: // cocoon
		p.servedLow += dur
		p.servedCocoon += dur
		p.countLow++
		p.countCocoon++
		p.owedLow -= dur
		p.owedCocoon -= dur
	}
	// 信用上限（负侧夹逼）——★ 按档独立夹逼，✗ 不许共用池级上限：
	// 共用时一次 batch 派发会把 owedLow 与 owedBatch 同时压到同一底，两本债同步归零，
	// 于是每轮"同时到期"由固定优先级裁决 ⇒ 排在后面的那档永久饿死（400 轮实测）。
	if p.creditCapLow > 0 && p.owedLow < -p.creditCapLow {
		p.owedLow = -p.creditCapLow
	}
	if p.creditCapCocoon > 0 && p.owedCocoon < -p.creditCapCocoon {
		p.owedCocoon = -p.creditCapCocoon
	}
	if p.creditCapBatch > 0 && p.owedBatch < -p.creditCapBatch {
		p.owedBatch = -p.creditCapBatch
	}
	// 正侧夹逼（★ 与负侧对称）—— 缺席不许被记成透支：不夹的话 30 h 茧会让 owedBatch 涨到 7h30m，
	// 一件 batch 到来后连吃 300 轮保留轮（"只吃一次"失效，交互 300 轮拿不到件）。
	// 剪掉的部分按账累计进 Truncated() 并落一条 DebtCapEvent，✗ 不许静默丢。
	p.clampPositive()
}

// clampPositive —— 三本债的正侧夹逼（✗ 不许用池级上限共用，理由同负侧：会同步归零）。
func (p *Picker) clampPositive() {
	p.clipDebt(&p.owedLow, p.debtCapLow, "low", classPool, &p.clipLow)
	p.clipDebt(&p.owedCocoon, p.debtCapCocoon, "cocoon", ClassCocoon, &p.clipCocoon)
	p.clipDebt(&p.owedBatch, p.debtCapBatch, "batch", ClassBatch, &p.clipBatch)
}

// clipDebt —— 单本债的正侧截断 + 留痕。cap <= 0 ⇒ 不封顶（消融形态）。
func (p *Picker) clipDebt(owed *time.Duration, cap time.Duration, acct string, cl Class, total *time.Duration) {
	if cap <= 0 || *owed <= cap {
		return
	}
	before := *owed
	*owed = cap
	clipped := before - cap
	*total += clipped
	p.clipSeq++
	ev := DebtCapEvent{Seq: p.clipSeq, Acct: acct, Class: cl, Owed: before, Cap: cap, Clipped: clipped}
	if len(p.clipEvents) < debtCapEventKeep {
		p.clipEvents = append(p.clipEvents, ev)
		return
	}
	copy(p.clipEvents, p.clipEvents[1:])
	p.clipEvents[len(p.clipEvents)-1] = ev
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// Debts —— 池级/ batch 两本债的读数（正 = 被欠服务）。保留旧签名给存量调用点。
func (p *Picker) Debts() (low, batch time.Duration) { return p.owedLow, p.owedBatch }

// Debts3 —— 三本债读数（low, cocoon, batch）。★ 审计/复核对拍用它：
// 只报两本（Debts）时，"cocoon 一本账根本不存在"这件事在看板上是隐形的。
func (p *Picker) Debts3() (low, cocoon, batch time.Duration) {
	return p.owedLow, p.owedCocoon, p.owedBatch
}

// CreditCaps —— 三个信用上限读数（0 = 未设上限）。
func (p *Picker) CreditCaps() (low, cocoon, batch time.Duration) {
	return p.creditCapLow, p.creditCapCocoon, p.creditCapBatch
}

// DebtCaps3 —— 三个**正债**上限读数（0 = 未封顶，仅消融形态）。
func (p *Picker) DebtCaps3() (low, cocoon, batch time.Duration) {
	return p.debtCapLow, p.debtCapCocoon, p.debtCapBatch
}

// Truncated —— 累计被正债上限剪掉的量（★ 剪掉 ≠ 没发生：这一列就是"债没被静默丢"的证据）。
func (p *Picker) Truncated() (low, cocoon, batch time.Duration) {
	return p.clipLow, p.clipCocoon, p.clipBatch
}

// CapEvents —— 最近若干次截断记录（副本，调用方随便改）。
func (p *Picker) CapEvents() []DebtCapEvent {
	return append([]DebtCapEvent(nil), p.clipEvents...)
}

// ReserveRoundsBudget —— 上限折成"该档最多能连吃几轮保留轮"（静态读数，审计/自检打印用）。
//
// 净还账速度 = (N−1)/N×d ⇒ 预算 = 上限 ÷ 该速度。R=1 ⇒ 三档都印 1.0。
func (p *Picker) ReserveRoundsBudget() (low, cocoon, batch float64) {
	pay := func(d time.Duration) float64 {
		n := p.cfg.ReserveN
		if d <= 0 || n <= 0 {
			return 0
		}
		return float64(n-1) * float64(d) / float64(n)
	}
	minLow := p.cfg.Nominal(ClassCocoon)
	if n := p.cfg.Nominal(ClassBatch); n < minLow {
		minLow = n
	}
	return float64(p.debtCapLow) / pay(minLow),
		float64(p.debtCapCocoon) / pay(p.cfg.Nominal(ClassCocoon)),
		float64(p.debtCapBatch) / pay(p.cfg.Nominal(ClassBatch))
}

// CapLine —— 一行可读摘要（生产日志 / 自检 / 审计打印都用它，✗ 别自己再拼一遍）。
func (p *Picker) CapLine() string {
	c1, c2, c3 := p.DebtCaps3()
	t1, t2, t3 := p.Truncated()
	s := fmt.Sprintf("正债上限 low=%v cocoon=%v batch=%v · 累计截断 low=%v cocoon=%v batch=%v（%d 次）",
		c1, c2, c3, t1, t2, t3, p.clipSeq)
	if n := len(p.clipEvents); n > 0 {
		s += " · 最近一次: " + p.clipEvents[n-1].String()
	} else {
		s += " · 尚未截断"
	}
	return s
}

// Noted —— 已记账的服务时长（读数面）。
func (p *Picker) Noted() (low, batch, all time.Duration) {
	return p.servedLow, p.servedBatch, p.servedAll
}

// Shares —— 份额读数：low = 非交互/全部；batch = batch/非交互。
func (p *Picker) Shares() (lowShare, batchShare float64) {
	if p.servedAll <= 0 {
		return 0, 0
	}
	lowShare = float64(p.servedLow) / float64(p.servedAll)
	if p.servedLow > 0 {
		batchShare = float64(p.servedBatch) / float64(p.servedLow)
	}
	return lowShare, batchShare
}

// Shares3 —— 三档份额读数：low = 非交互/全部；cocoon = cocoon/非交互；batch = batch/非交互。
func (p *Picker) Shares3() (low, cocoon, batch float64) {
	low, batch = p.Shares()
	return low, p.ShareCocoon(), batch
}

// ShareCocoon —— cocoon 在非交互池里的份额（读数面：判"cocoon 是不是被 batch 吞了"用它）。
func (p *Picker) ShareCocoon() float64 {
	if p.servedLow <= 0 {
		return 0
	}
	return float64(p.servedCocoon) / float64(p.servedLow)
}

// Reset —— 清三本账 + 保留轮轮转（重启恢复/换队列时用；测试也用它摆位）。
func (p *Picker) Reset() {
	p.servedLow, p.servedCocoon, p.servedBatch, p.servedAll = 0, 0, 0, 0
	p.owedLow, p.owedCocoon, p.owedBatch = 0, 0, 0
	p.countLow, p.countCocoon, p.countBatch, p.countAll = 0, 0, 0, 0
	p.clipLow, p.clipCocoon, p.clipBatch = 0, 0, 0
	p.clipEvents, p.clipSeq = nil, 0
	p.reserveSeq = 0
	p.lastReserve = map[Class]int64{}
}

// longestLow —— 最久等的非交互候选（等待不足 minWait 的一律不算，防"刚入队的件空转保留轮"）。
func longestLow(cands []Item, now time.Time, minWait time.Duration) int {
	return longestOf(cands, now, minWait, false)
}

// longestOfClass —— 最久等的指定档候选（反向保留位用）。
func longestOfClass(cands []Item, now time.Time, minWait time.Duration, c Class) int {
	return longestOf(cands, now, minWait, true, c)
}

// longestOf —— 共用实现；byClass=false 时跳过交互件（= 非交互全收）。
func longestOf(cands []Item, now time.Time, minWait time.Duration, byClass bool, only ...Class) int {
	best := -1
	var bestWait time.Duration
	for i := range cands {
		if byClass {
			if cands[i].Class != only[0] {
				continue
			}
		} else if cands[i].Class == ClassInteractive {
			continue
		}
		var w time.Duration
		if !cands[i].Enqueued.IsZero() {
			w = now.Sub(cands[i].Enqueued)
		}
		if w < minWait {
			continue
		}
		if best < 0 || w > bestWait || (w == bestWait && less(cands[i], cands[best])) {
			best, bestWait = i, w
		}
	}
	return best
}

// less —— 确定性先后：先入队者先（零值视为"最老"，老件不吃亏）；再按 Key。
func less(a, b Item) bool {
	if !a.Enqueued.Equal(b.Enqueued) {
		if a.Enqueued.IsZero() != b.Enqueued.IsZero() {
			return a.Enqueued.IsZero()
		}
		return a.Enqueued.Before(b.Enqueued)
	}
	return a.Key < b.Key
}

// SortByScore —— 调试/读数用：按"此刻的得分"降序排一份副本（✗ 不要拿它当调度路径——
// 派发必须走 Pick，因为 Pick 里还有保留位这一层）。返回新副本，不改入参。
func (p *Picker) SortByScore(cands []Item, device string, now time.Time, sticky Sticky) []Item {
	out := append([]Item(nil), cands...)
	type scored struct {
		sc int
		it Item
	}
	tmp := make([]scored, len(out))
	for i, it := range out {
		tmp[i] = scored{p.Score(it, device, now, sticky), it}
	}
	sort.SliceStable(tmp, func(i, j int) bool {
		if tmp[i].sc != tmp[j].sc {
			return tmp[i].sc > tmp[j].sc
		}
		return less(tmp[i].it, tmp[j].it)
	})
	for i := range tmp {
		out[i] = tmp[i].it
	}
	return out
}

// ── 五、运行期旋钮：老化单位 / 保留位 N（queue-aging · queue-reserve）──────────
//
// ★ 本包仍然**不读进程环境**（文件头「只做决策」那条不破）：解析写成纯函数，
//   调用方把 `os.Getenv` 的取值器传进来 ⇒「aging=0 ⇒ 关闭」可逐字单测，
//   不必 fork 子进程、也不必改全局 env。

const (
	// EnvQueueAgingSeconds —— 老化单位（秒）。缺省 30（= Q-E 定案）；
	// **0 = 关闭老化**（得分里不含老化项，逐字回到「只看档位 + 入队先后」）。
	EnvQueueAgingSeconds = "ZERG_QUEUE_AGING_S"
	// EnvQueueReserveN —— 保留位 N（同 slice 同时在跑的上限也用同一枚）。
	// 缺省 4（= Q-E 定案）；**0 = 关闭保留位**（三闸恒 false，账照记）。
	EnvQueueReserveN = "ZERG_QUEUE_RESERVE_N"
)

// QueueKnobs —— 两枚旋钮的解析结果。每个值都交代「从哪来 / 有没有被拒」——
// ✗ 不许把非法值静默读成 0（那等于悄悄关机，还不留痕）。
type QueueKnobs struct {
	AgingSeconds int      // 老化单位（秒）；0 = 关闭
	ReserveN     int      // 保留位 N；0 = 关闭
	Warnings     []string // 非法值被拒、回落缺省的记录（调用方负责打印）
}

// ParseQueueKnobs —— 从取值器读两枚旋钮（纯函数，判据可单测）。
//
//	未设置 / 空 ⇒ 缺省（30 s / 4）
//	"0"        ⇒ 关闭（老化 ⇒ AgingStep<0；保留位 ⇒ ReserveOff）
//	正整数     ⇒ 照用
//	非法/负数  ⇒ 回缺省 + 一条 Warnings
func ParseQueueKnobs(get func(string) string) QueueKnobs {
	k := QueueKnobs{AgingSeconds: int(AgingUnitDefault / time.Second), ReserveN: ReserveNDefault}
	if get == nil {
		return k
	}
	if raw := strings.TrimSpace(get(EnvQueueAgingSeconds)); raw != "" {
		if n, err := strconv.Atoi(raw); err != nil {
			k.Warnings = append(k.Warnings, fmt.Sprintf("%s=%q 不是整数 ⇒ 回缺省 %ds", EnvQueueAgingSeconds, raw, k.AgingSeconds))
		} else if n < 0 {
			k.Warnings = append(k.Warnings, fmt.Sprintf("%s=%d 为负数 ⇒ 回缺省 %ds（要关闭请写 0）", EnvQueueAgingSeconds, n, k.AgingSeconds))
		} else {
			k.AgingSeconds = n
		}
	}
	if raw := strings.TrimSpace(get(EnvQueueReserveN)); raw != "" {
		if n, err := strconv.Atoi(raw); err != nil {
			k.Warnings = append(k.Warnings, fmt.Sprintf("%s=%q 不是整数 ⇒ 回缺省 %d", EnvQueueReserveN, raw, k.ReserveN))
		} else if n < 0 {
			k.Warnings = append(k.Warnings, fmt.Sprintf("%s=%d 为负数 ⇒ 回缺省 %d（要关闭请写 0）", EnvQueueReserveN, n, k.ReserveN))
		} else {
			k.ReserveN = n
		}
	}
	return k
}

// Config —— 把旋钮落进缺省配置（其余旋钮一字不动）。
func (k QueueKnobs) Config() Config {
	c := DefaultConfig()
	if k.AgingSeconds <= 0 {
		// 关闭老化：Step/Cap 取 -1。normalized() 只补 **0 值**，负值原样留下；
		// AgingScore 见 Step<=0 直接返回 0 ⇒ 得分里没有老化项。
		c.AgingStep, c.AgingCap = -1, -1
	} else {
		c.AgingUnit = time.Duration(k.AgingSeconds) * time.Second
	}
	if k.ReserveN <= 0 {
		// 关闭保留位：三个 Due 闸恒 false。ReserveN 落 1（不是 0/−1）——
		// 账本除法按 `maxInt(ReserveN,1)`、Check() 也不收负数；关闸靠 ReserveOff 这个显式旗标。
		c.ReserveOff, c.ReserveN = true, 1
	} else {
		c.ReserveN = k.ReserveN
	}
	return c
}

// String —— 一行可读（启动日志直接印：这台机器上到底开没开、N 是几）。
func (k QueueKnobs) String() string {
	aging := fmt.Sprintf("aging=%ds（每 %ds +%d，封顶 +%d）", k.AgingSeconds, k.AgingSeconds, AgingStepDefault, AgingCapDefault)
	if k.AgingSeconds <= 0 {
		aging = "aging=关（ZERG_QUEUE_AGING_S=0）"
	}
	res := fmt.Sprintf("保留位 N=%d（同 slice 上限=%d）", k.ReserveN, k.ReserveN)
	if k.ReserveN <= 0 {
		res = "保留位=关（ZERG_QUEUE_RESERVE_N=0，同 slice 上限不限）"
	}
	return aging + " · " + res
}

// ── 六、解释面：一次挑选的完整理由（日志 / 自检 / 审计都印这一处）──────────────

// RankLine —— 一件候选的得分明细（Base 档位权重 · Aging 老化 · Sticky 粘性）。
type RankLine struct {
	Index  int           // 原候选下标（排完序还能回指）
	Key    string        // 任务 id
	Class  Class         // 档位
	Slice  string        // 片 id（空 = 不参与同 slice 上限）
	Wait   time.Duration // 已等时长
	Base   int           // 档位基础分
	Aging  int           // 老化加分
	Sticky int           // 粘性加分
	Total  int           // 三项之和（= Pick 第 2 步的比分）
}

// Detail —— 「基础 120 + 老化 10（等 31s）+ 粘性 0 = 130」。
func (r RankLine) Detail() string {
	return fmt.Sprintf("基础 %d + 老化 %d（等 %s）+ 粘性 %d = %d",
		r.Base, r.Aging, r.Wait.Round(time.Second), r.Sticky, r.Total)
}

// Decision —— 一次挑选的**完整解释**：下标 / 原因 / 赢家 / 全序排名 / 保留位说明。
type Decision struct {
	Index  int        // 候选下标（-1 = 空）
	Reason string     // ReasonScore / ReasonReserved*
	Winner RankLine   // 赢家的得分明细
	Ranked []RankLine // 分数面全序（降序；含赢家）
	Note   string     // 保留位那一段的说明（为空 = 纯分数面选出）
}

// Explain —— 一行可读：「选 X（reason=…）· 分数 … · 排名 #1 … #2 …」。
//
// ★ 日志直接印它即为「为何这个先跑」的完整答案：分数三项可核对、排名可复现；保留位那一步单列。
func (d Decision) Explain() string {
	if d.Index < 0 {
		return "无候选"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "选 %s（reason=%s · class=%s）· %s", d.Winner.Key, d.Reason, d.Winner.Class, d.Winner.Detail())
	if d.Note != "" {
		b.WriteString(" · " + d.Note)
	}
	b.WriteString(" · 排名")
	for i := range d.Ranked {
		if i == 3 {
			fmt.Fprintf(&b, " …（共 %d 件）", len(d.Ranked))
			break
		}
		fmt.Fprintf(&b, " #%d %s=%d", i+1, d.Ranked[i].Key, d.Ranked[i].Total)
	}
	return b.String()
}

// ── 七、同 slice 保留位（`ZERG_QUEUE_RESERVE_N`）────────────────────────────
//
// ★ 「N=4」同时管两件事：① 非交互池的保留份额（上面三本账）；② **同一片同时在跑
// 的件数**。后者不是"插队"而是"别让一片把池子占满"：第 N+1 件留在队列里等，
// 等该片有件跑完再参与竞争（不前插、不改状态、不丢件）。
//
// 这里只做**候选筛选**（纯函数）—— 状态机在 api 层，本包一行不碰。

// EligibleBySlice —— 按「同 slice 在跑上限」筛候选。
//
// running：各 slice 当前在跑件数（调用方从自己的 running 容器算）。
// capN   ：上限（<=0 ⇒ 不限，全放行）。
// 返回：可参与本轮竞争的**原下标**（保序）+ 被挡下的件数。
//
// ★ 空 slice 的件**永不被挡**：普通任务没有片身份，不该凭空吃一条上限。
func EligibleBySlice(items []Item, running map[string]int, capN int) (keep []int, blocked int) {
	keep = make([]int, 0, len(items))
	for i := range items {
		sid := strings.TrimSpace(items[i].Slice)
		if capN <= 0 || sid == "" || running[sid] < capN {
			keep = append(keep, i)
			continue
		}
		blocked++
	}
	return keep, blocked
}
