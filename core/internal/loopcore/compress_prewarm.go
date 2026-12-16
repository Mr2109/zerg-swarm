package loopcore

// compress_prewarm.go — 【压缩·14】异步预压（2026-11-05）·【压缩·15】段边界键（2026-11-05）
//
// 要什么：摘要生成要 2–4 分钟（真机实测见交付记录）。等到撞线才开始算 = 用户干等这一整段。
// 改成两段式：
//
//	用量 ≥ 可用窗口×0.45 ⇒ 后台先算一次摘要（**只算不写**：不动 msgs、不落库、不发 compact 事件）
//	用量 ≥ 可用窗口×0.50（= 触发线）⇒ 缓存新鲜且**被摘要段一致** ⇒ **直接回放**已备好的摘要
//
// 【压缩·15】为什么键要从「整集指纹」改成「被摘要段的边界」：
//
//	旧键 = fingerprint(全量 msgs + model + budget)。预压只在用量 <0.5 时起，而撞线那一轮的
//	msgs 必已新增（主循环每轮 append）⇒ 整集指纹必变 ⇒ 预压结果**几乎永远用不上**，
//	撞线时照样走同步算（摘要实测 15.0s）—— 预压白烧一发算力。
//
//	新键 = (段起点 id, 段终点 id, model, 预算档)，只认「本次要被压掉的那一段」：
//	  · 段外新增（撞线那轮追加的消息落进尾部；尾部逐字保留、不参与摘要）⇒ 键不变 ⇒ **命中**；
//	  · 段边界移动（尾部吐出旧消息 ⇒ 段尾前移 / 段内增删改）⇒ 键变 ⇒ **回旧同步路**。
//	★ 段边界变了就**绝不复用**旧摘要：那不是「差不多的段」，回放它会让压缩产物与现场算
//	  逐字不同 —— 等于偷偷改压缩算法。宁重算（15s），不错用。
//
// 铁律（与任务约束逐条对应）：
//  1. **不改压缩算法**：预压跑的是同一段代码（compactMessagesViaCompress 的 rec 模式，
//     free 剪枝 / summary / guard / 安检 / 脱敏一字不动），只是把摘要结果收进槽位而不交出 msgs；
//     命中时回放的也是摘要器当次交回的同一段文本 ⇒ 发送面字节与「现场算」逐字相同。
//  2. **不改存储面**：槽位只在进程内存；chat.db 永远存原文（压缩仍只发生在发送面）。
//  3. **并发安全**：同会话不得两次并发预压（tryStart 单飞闸）；槽位读写同一把锁。
//  4. **缓存失效**：段边界变 / 段内内容变（digest 变）· 超 TTL（默认 10 分钟）· 进程重启（内存态）。
//
// 阈值口径的来源（盘上现状，不是本文件的发明）：
//   - 触发线 = resolveCompactBudget(cfg)：调用方在 chat_handlers.go 传
//     chat.CompactThresholdFor(model, sysPrompt, "").Threshold
//     = (ctx − system − tools − 输出预留 − 安全余量) × 比例（chat_compact.go）
//     ⇒「可用窗口 × 0.5」（压缩·02 后工具定义与预留输出也在扣减项里）。
//   - 预压起点 = 可用窗口 × 0.45 ⇒ 在同一条阈值线上就是 ×(0.45/0.5) = ×0.9。
//   两个比例都只出现在下面这一处，改口径只改这里。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/compress"
)

const (
	// compactTriggerRatio —— 阈值线占「可用窗口」的比例（压缩·02/压缩·14 口径：×0.5）。
	compactTriggerRatio = 0.5
	// compactPrewarmRatio —— 预压起点（可用窗口 × 0.45；比阈值线早 10%）。
	compactPrewarmRatio = 0.45
	// compactPrewarmTTLDefault —— 预压摘要的新鲜期（过期即弃，宁重算不用旧摘要）。
	compactPrewarmTTLDefault = 10 * time.Minute
	// compactPrewarmTTLEnv —— TTL 覆写（秒；非正数/坏值一律回默认）。
	compactPrewarmTTLEnv = "ZERG_COMPACT_PREWARM_TTL_S"
	// compactPrewarmTimeout —— 一次预压的墙钟上限（单批摘要的 deadline 仍由 Policy.Deadline 管）。
	compactPrewarmTimeout = 10 * time.Minute
	// compactPrewarmMinGap —— 同会话两次预压的最小间隔（防「每轮都起一次摘要」把算力烧穿）。
	compactPrewarmMinGap = 60 * time.Second
)

// compactPrewarmAsync —— 起后台任务的方式（测试替换成同步执行，好断言）。
var compactPrewarmAsync = func(f func()) { go f() }

// ── 键：被摘要段的边界（压缩·15）────────────────────────────────────
//
// 段 id 口径 = sha256(role, content, tool_call_id, tool_calls)[:8] —— 正好是摘要器
// **唯一会读到的四个字段**（见 compactSummaryFn / msgsToSegments）：这四格相同 ⇒ 摘要依据相同。
// 只看 role+条数会在「同条数不同正文」上错误命中，那正是任务禁止的「降级为错用旧摘要」。

// compactSegmentBound —— 「本次要被压掉的那一段」的身份。
type compactSegmentBound struct {
	from   string // 段首消息 id（8 位短哈希）
	to     string // 段尾消息 id
	n      int    // 段内条数
	digest string // 段内消息 id 序列的摘要（16 位）：段内任一消息被改/增删 ⇒ 变
}

// key —— 缓存键：(段起点 id, 段终点 id, model, 预算档)。
// 段为空（n==0）⇒ 键为空 ⇒ 既不写也不读（无段可压）。
func (b compactSegmentBound) key(model string, budget int) string {
	if b.n == 0 || b.from == "" || b.to == "" {
		return ""
	}
	return fmt.Sprintf("%s\x00%d\x00%s\x00%s\x00%s", model, budget, b.from, b.to, b.digest)
}

// String —— 日志用形态：`<from>..<to>`。
func (b compactSegmentBound) String() string {
	if b.n == 0 {
		return "<空段>"
	}
	return b.from + ".." + b.to
}

// compactMsgID —— 一条消息的身份（8 位短哈希）。
func compactMsgID(m map[string]any) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00", bridgeString(m["role"]),
		bridgeContentText(m["content"]), bridgeString(m["tool_call_id"]))
	if tcs := bridgeToolCalls(m["tool_calls"]); len(tcs) > 0 {
		if b, err := json.Marshal(tcs); err == nil {
			h.Write(b)
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:8]
}

// compactSummarizedSegment —— 「本次会被摘要的那一段」，与 compactMessagesViaCompressMode
// 的取段口径**逐步同构**（compress_wire.go:442-454）：
//
//	work, priors := splitPriorSummaries(msgs)
//	head, tail   := splitTail(work, budget)
//	toSum, rest  := splitHeadByCap(head, compactSumMaxTokens)
//	toSum         = priors + toSum
//
// ★ 为什么这里必须镜像而不是「顺手改调用点」：wire 的取段是发送面的既有口径，
// 改它就是改压缩算法。镜像的漂移由 TestPrewarmHitProductByteIdenticalToSync 兜住
// —— 段一旦对不上，命中产物与同步产物就不再逐字节相同，那条判据立刻红。
func compactSummarizedSegment(msgs []map[string]any, budget int) []map[string]any {
	work, priors := splitPriorSummaries(msgs)
	head, _ := splitTail(work, budget)
	if len(head) == 0 {
		return nil
	}
	toSum, _ := splitHeadByCap(head, compactSumMaxTokens)
	if len(toSum) == 0 {
		return nil
	}
	if len(priors) > 0 {
		toSum = append(append([]map[string]any(nil), priors...), toSum...)
	}
	return toSum
}

// compactSegmentBoundOf —— 段 → 边界身份。
func compactSegmentBoundOf(seg []map[string]any) compactSegmentBound {
	if len(seg) == 0 {
		return compactSegmentBound{}
	}
	from, h := "", sha256.New()
	for i, m := range seg {
		id := compactMsgID(m)
		if i == 0 {
			from = id
		}
		h.Write([]byte(id))
		h.Write([]byte{'\n'})
	}
	return compactSegmentBound{
		from:   from,
		to:     compactMsgID(seg[len(seg)-1]),
		n:      len(seg),
		digest: hex.EncodeToString(h.Sum(nil))[:16],
	}
}

// compactSegmentKey —— 生产口径（压缩·15）：只认「被摘要段」。
func compactSegmentKey(model string, budget int, msgs []map[string]any) (string, compactSegmentBound) {
	b := compactSegmentBoundOf(compactSummarizedSegment(msgs, budget))
	return b.key(model, budget), b
}

// compactWholeSetKey —— 旧口径（压缩·14）：整集指纹。
// 生产**不再使用**，只留作命中率夹具的「改前」基线（同一节奏下量 0% vs 改后）。
func compactWholeSetKey(model string, budget int, msgs []map[string]any) (string, compactSegmentBound) {
	b := compactSegmentBoundOf(compactSummarizedSegment(msgs, budget))
	return compactFingerprint(model, budget, msgs), b
}

// compactPrewarmKeyFn —— 键口径的唯一取法：写侧（maybePrewarmCompaction）与读侧
// （wrapSummarizeWithPrewarm）都走它，绝不各算一套（各算一套正是「预压了却从不命中」的来源）。
// 生产恒为 compactSegmentKey；只有命中率夹具会临时换成 compactWholeSetKey 量基线。
var compactPrewarmKeyFn = compactSegmentKey

// ── 会话级槽位 ────────────────────────────────────────────────────

// compactPrewarmEntry —— 会话级槽位的一格：摘要文本（按摘要器调用次序）+ 键 + 段边界 + 生成时刻。
type compactPrewarmEntry struct {
	key   string
	bound compactSegmentBound
	segs  []string
	at    time.Time
}

// prewarmLookupStatus —— 未命中的**原因**也要能分别落日志（段边界变 / 过期 / 无缓存）。
// 为什么重要：「未命中」是一个笼统结论，段边界变说明预压白算了、过期说明 TTL 太短、无缓存
// 说明预压压根没起 —— 三种病灶，三种修法。
type prewarmLookupStatus int

const (
	prewarmLookupNone prewarmLookupStatus = iota
	prewarmLookupHit
	prewarmLookupExpired
	prewarmLookupOtherSegment
)

// compactPrewarmStore —— 会话级预压槽位（进程内存；重启即空）。
type compactPrewarmStore struct {
	mu      sync.Mutex
	entries map[string]compactPrewarmEntry
	busy    map[string]bool      // 单飞闸：该会话有预压在飞
	lastAt  map[string]time.Time // 上次预压**起**的时刻（min gap）
	ttl     time.Duration
	now     func() time.Time
}

var compactPrewarm = newCompactPrewarmStore()

func newCompactPrewarmStore() *compactPrewarmStore {
	ttl := compactPrewarmTTLDefault
	if v := strings.TrimSpace(os.Getenv(compactPrewarmTTLEnv)); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			ttl = time.Duration(n) * time.Second
		}
	}
	return &compactPrewarmStore{
		entries: map[string]compactPrewarmEntry{},
		busy:    map[string]bool{},
		lastAt:  map[string]time.Time{},
		ttl:     ttl,
		now:     time.Now,
	}
}

// lookup —— 取同一段的新鲜摘要；过期格顺手清掉。
// 返回 (格, 状态)：未命中时也把格带回去 —— 「段边界已变」那条日志要打**旧边界**。
func (s *compactPrewarmStore) lookup(session, key string) (compactPrewarmEntry, prewarmLookupStatus) {
	if session == "" || key == "" {
		return compactPrewarmEntry{}, prewarmLookupNone
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[session]
	if !ok {
		return compactPrewarmEntry{}, prewarmLookupNone
	}
	if s.now().Sub(e.at) > s.ttl { // 超 TTL ⇒ 失效（先判过期：过期格不该被说成「段变了」）
		delete(s.entries, session)
		return e, prewarmLookupExpired
	}
	if e.key != key { // 被摘要的那一段变了（边界移动 / 段内增删改）⇒ 失效
		return e, prewarmLookupOtherSegment
	}
	return e, prewarmLookupHit
}

func (s *compactPrewarmStore) put(session, key string, bound compactSegmentBound, segs []string) {
	if session == "" || key == "" || len(segs) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries[session] = compactPrewarmEntry{
		key:   key,
		bound: bound,
		segs:  append([]string(nil), segs...),
		at:    s.now(),
	}
}

// tryStart —— 单飞闸：同会话已有预压在飞 ⇒ false（不起第二次）。
func (s *compactPrewarmStore) tryStart(session string) bool {
	if session == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy[session] {
		return false
	}
	s.busy[session] = true
	s.lastAt[session] = s.now()
	return true
}

func (s *compactPrewarmStore) done(session string) {
	s.mu.Lock()
	delete(s.busy, session)
	s.mu.Unlock()
}

// tooSoon —— 距上次预压不足 min gap（防每轮起一发摘要）。
func (s *compactPrewarmStore) tooSoon(session string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	at, ok := s.lastAt[session]
	if !ok {
		return false
	}
	return s.now().Sub(at) < compactPrewarmMinGap
}

// reset —— 清空（仅测试用）。
func (s *compactPrewarmStore) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries = map[string]compactPrewarmEntry{}
	s.busy = map[string]bool{}
	s.lastAt = map[string]time.Time{}
}

// ── 阈值：唯一口径 ────────────────────────────────────────────────

// compactUsageTokens —— 用量（与触发判据、预压判据同一把尺：compress.EstimateTokens）。
//
// ★ 2026-11-07：补齐 tool_calls —— 与 chat.compactMessageTokens 逐项同形。
// ★ 2026-11-10（task-1794116303002373000）：不再计 reasoning（与 chat 侧同批改）。
// 阈值问的是「下一轮要重发多少」，思考流不重发 ⇒ 计进去只会让每轮都高估。
// 思考量另走 compactReasoningTokensOf 单列（只供观测）。
func compactUsageTokens(msgs []map[string]any) int {
	total := 0
	for _, m := range msgs {
		total += compress.EstimateTokens(bridgeContentText(m["content"]))
		if tcs := bridgeToolCalls(m["tool_calls"]); len(tcs) > 0 {
			if b, err := json.Marshal(tcs); err == nil {
				total += compress.EstimateTokens(string(b))
			}
		}
	}
	return total
}

// compactReasoningTokensOf —— 历史里思考流的 token 总量（只供观测/事件，不进阈值判据）。
func compactReasoningTokensOf(msgs []map[string]any) int {
	total := 0
	for _, m := range msgs {
		if r := bridgeString(m["reasoning"]); r != "" {
			total += compress.EstimateTokens(r)
		}
	}
	return total
}

// CompactUsageTokens —— compactUsageTokens 的**导出钩子**（2026-11-07）。
//
// 为什么导出：触发判据的尺只能有一把。夹具/调用方若要「按生产口径校准预算」
// （取某一轮开头的用量当触发线），必须调这里，而不是自己再数一遍 content
// —— 自己数一遍正是 TestCompact10StepTaskSurvivesCompaction 校准偏小、
// 压缩提前到第 10 轮的来源（content-only 比真口径少了 reasoning 与 tool_calls）。
//
// 导出的是**同一份实现**（本函数体只有一次调用），不存在第二个口径：
// 要改口径，改 compactUsageTokens，本钩子自动跟随。
func CompactUsageTokens(msgs []map[string]any) int { return compactUsageTokens(msgs) }

// compactPrewarmTokens —— 预压起点（阈值线 × 0.45/0.5 = ×0.9）。
func compactPrewarmTokens(cfg Config) int {
	return int(float64(resolveCompactBudget(cfg)) * compactPrewarmRatio / compactTriggerRatio)
}

// compactPrewarmEligible —— 预压判据：**只看用量比例**（[预压起点, 阈值线)），不看条数闸。
//
// 为什么必须与 shouldCompact 分开（2026-11-05）：shouldCompact 回答的是「要不要真压」，其中
// compactMinMsgs=30 那一道在小消息节奏下先于 token 线触发（30 条短消息远不到阈值）⇒ 真压每轮
// 都在跑。预压若跟着那道闸走，[0.9B, B) 这一段永远进不去：条数闸先开口 ⇒ 预压位走不到，
// 或者压根没轮到预压（实测该形态下预压一次都不起）。
// ⇒ 两条线各判各的：条数闸只管真压；预压只问「用量到没到预压起点、还没撞线」。
func compactPrewarmEligible(msgs []map[string]any, cfg Config) bool {
	used := compactUsageTokens(msgs)
	return used >= compactPrewarmTokens(cfg) && used < resolveCompactBudget(cfg)
}

// ── 整集指纹：仅「改前」基线与 TTL 夹具用（生产键见 compactSegmentKey）─────────

// compactFingerprint —— 会话消息集指纹（模型 + 预算 + 每条 role/content/tool_call_id/tool_calls）。
//
// 为什么连 tool_calls 一起算：压缩后的配对闸只看 id，id 变了摘要依据就变了；
// 只看正文会在「同文不同调用」上给出错误命中。
func compactFingerprint(model string, budget int, msgs []map[string]any) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%d\x00", model, budget)
	for _, m := range msgs {
		fmt.Fprintf(h, "%s\x00%s\x00%s\x00", bridgeString(m["role"]),
			bridgeContentText(m["content"]), bridgeString(m["tool_call_id"]))
		if tcs := bridgeToolCalls(m["tool_calls"]); len(tcs) > 0 {
			if b, err := json.Marshal(tcs); err == nil {
				h.Write(b)
			}
		}
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ── 预压模式下的摘要收集器 ────────────────────────────────────────

// compactRecorder —— 预压模式：只把摘要器每次交回的文本收下来（**不交出 msgs**）。
type compactRecorder struct {
	mu   sync.Mutex
	segs []string
}

func (r *compactRecorder) add(s string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.segs = append(r.segs, s)
	r.mu.Unlock()
}

func (r *compactRecorder) list() []string {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.segs...)
}

// wrapSummarizeWithPrewarm —— 摘要注入面的三态（收 / 回放 / 现场算）。
//
//	rec != nil  ⇒ 预压：现场算并收进 rec（只算不写，不发事件、不判约束）
//	rec == nil  ⇒ 发送面：段边界一致且新鲜 ⇒ 按序回放；否则现场算（旧行为）
func wrapSummarizeWithPrewarm(rec *compactRecorder, session, model string, budget int,
	msgs []map[string]any, live compress.SummarizerFunc) compress.SummarizerFunc {

	if rec != nil {
		return func(sctx context.Context, segs []compress.Segment) ([]compress.Segment, error) {
			out, err := live(sctx, segs)
			if err != nil {
				return nil, err
			}
			for i := range out {
				rec.add(out[i].Text)
			}
			return out, nil
		}
	}

	// 键 = 本次**真要压的那一段**的边界（不是整集）：段外新增不让它失效。
	key, bound := compactPrewarmKeyFn(model, budget, msgs)
	var cached compactPrewarmEntry
	status := prewarmLookupNone
	if session != "" && key != "" {
		cached, status = compactPrewarm.lookup(session, key)
	}
	switch status {
	case prewarmLookupHit:
		log.Printf("✅ 预压命中 %s（段 %s..%s · %d 条 · 摘要 %d 段）",
			session, bound.from, bound.to, bound.n, len(cached.segs))
	case prewarmLookupOtherSegment:
		// 段边界已变 ⇒ 旧摘要一个字都不用，回同步路重算。
		// 端点相同、只有中段变了（digest 变）也走这条：日志别谎报「边界变了」。
		if cached.bound.from == bound.from && cached.bound.to == bound.to {
			log.Printf("⚠️ 预压未命中 %s（段内内容已变 %s..%s）⇒ 同步算",
				session, bound.from, bound.to)
		} else {
			log.Printf("⚠️ 预压未命中 %s（段边界已变 %s..%s → %s..%s）⇒ 同步算",
				session, cached.bound.from, cached.bound.to, bound.from, bound.to)
		}
	case prewarmLookupExpired:
		log.Printf("⚠️ 预压未命中 %s（缓存已过期 %s..%s）⇒ 同步算",
			session, cached.bound.from, cached.bound.to)
	case prewarmLookupNone:
		if session != "" && key != "" {
			log.Printf("⚠️ 预压未命中 %s（无缓存）⇒ 同步算", session)
		}
	}
	var mu sync.Mutex
	idx := 0
	return func(sctx context.Context, segs []compress.Segment) ([]compress.Segment, error) {
		mu.Lock()
		i := idx
		idx++
		replay := ""
		if status == prewarmLookupHit && i < len(cached.segs) {
			replay = cached.segs[i]
		}
		mu.Unlock()
		if replay != "" {
			// 与现场算的产出同形同字节（Kind/Text/Source 全部一致）——回放不是另一种压缩。
			return []compress.Segment{{
				Kind:   compress.KindRepresentation,
				Text:   replay,
				Source: "loopcore-summary",
			}}, nil
		}
		return live(sctx, segs)
	}
}

// ── 入口：临近阈值时起预压 ────────────────────────────────────────

// maybePrewarmCompaction —— 用量落在 [可用窗口×0.45, 阈值线) 时后台起一次摘要。
//
// 返回 true 表示本次**真的起了**一次预压（测试与日志用）。不满足条件的每一种情形都返回 false
// 且**不产生任何副作用**：用量没进预压带（低于预压起点 / 已到线该真压）/ 同一段已有新鲜缓存 /
// 同会话已有预压在飞 / 距上次预压不足 min gap / 无会话或无摘要器。
//
// ★ 判据**只看用量比例**，不看 compactMinMsgs 条数闸（见 compactPrewarmEligible）。
// 调用点要把它放在本轮 amend 之后，且**不要**套在 shouldCompact 的 else 支里 —— 条数闸只管真压。
func maybePrewarmCompaction(ctx context.Context, cfg Config, model string, d Deps, msgs []map[string]any) bool {
	if compactLegacyForced() || d.Infer == nil || strings.TrimSpace(d.Session) == "" {
		return false
	}
	// 判据只看用量比例（compactPrewarmEligible）：条数闸只回答「要不要真压」，不参与预压。
	if !compactPrewarmEligible(msgs, cfg) {
		return false
	}
	used := compactUsageTokens(msgs)
	budget := resolveCompactBudget(cfg)
	key, bound := compactPrewarmKeyFn(model, budget, msgs)
	if key == "" {
		return false // 没有可压的段 ⇒ 预压没有意义
	}
	if _, st := compactPrewarm.lookup(d.Session, key); st == prewarmLookupHit {
		return false // 同一段的摘要已在槽里且新鲜
	}
	if compactPrewarm.tooSoon(d.Session) {
		return false // 刚压过一轮：别每轮都烧一发摘要
	}
	if !compactPrewarm.tryStart(d.Session) {
		return false // 单飞：同会话不得两次并发预压
	}
	// 快照：预压只看起跑那一刻的消息集（主循环随后对 msgs 的改动不参与，键也不含它们）。
	snapshot := append([]map[string]any(nil), msgs...)
	log.Printf("⏱ 预压起 %s used=%d/%d（段 %s..%s · %d 条）",
		d.Session, used, budget, bound.from, bound.to, bound.n)
	compactPrewarmAsync(func() {
		defer compactPrewarm.done(d.Session)
		bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), compactPrewarmTimeout)
		defer cancel()
		segs := computePrewarmSummaries(bg, cfg, model, d, snapshot)
		if len(segs) == 0 {
			log.Printf("⚠️ 预压无产出 %s（摘要不可用/算法侧拒绝）⇒ 撞线时照旧同步算", d.Session)
			return
		}
		compactPrewarm.put(d.Session, key, bound, segs)
		log.Printf("✅ 预压完成 %s（段 %s..%s · %d 条 · 摘要 %d 段 · used=%d/%d）",
			d.Session, bound.from, bound.to, bound.n, len(segs), used, budget)
	})
	return true
}

// computePrewarmSummaries —— 只算不写地跑一遍压缩，把摘要器交回的文本收下来。
//
// 观测面纪律：预压**不是**一次压缩 ⇒ Events 置空（不发 compact_result）、不判 must_survive
// （约束校验的唯一判点是发送面那一次，预压提前判会造出「预压失败但真压成功」的假象）。
func computePrewarmSummaries(ctx context.Context, cfg Config, model string, d Deps, msgs []map[string]any) []string {
	rec := &compactRecorder{}
	bg := d
	bg.Events = nil
	bg.MustSurvive = nil
	compactMessagesViaCompressMode(ctx, cfg, model, bg, msgs, rec)
	return rec.list()
}
