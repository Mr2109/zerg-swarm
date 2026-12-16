// chat_compact_v2.go — 丙批（2026-09-10 Mr2109拍板）：压缩单一入口 MaybeCompact
// 设计依据: Zerg-docs/01-设计/设计-虫族记忆体系.md §4.2「压缩单一入口 + 冷却 + 召回指针」
//
//	① 单一入口: 阈值 max(min(ctx×0.5, 8000), 2000)（沿用 chat_compact.go 的 CompactTriggerTokens）
//	② 算法选路: LLMLingua-2（注入式 CompactFn——删除式、快）优先；
//	            失败/未加载 → LLM 结构化摘要（注入式 SummarizeFn——现有 6 段模板）
//	③ 会话级失败冷却: 60s → 300s → 900s（连续失败递增）——落 ~/.zerg/state/compact_cooldown.json
//	            冷却内不再重试；force（手动触发）或 provider 明确返回上下文超限可无视冷却一次
//	④ 3 次连续失败硬熔断: 停用该会话压缩（直到冷却到期 / 手动重置），写日志
//	⑤ 召回指针: 压缩时向 ~/.zerg/state/compact_journal.jsonl 追写 {session_id, from_id, to_id, summary_id, at}
//	            摘要消息文本尾部附 (可搜回:session_search(session_id=..., around_id=...))
//	⑥ 软归档语义保持: MarkCompacted(active=0, compacted=1) 不动
//	⑦ 失败冷却按错误类型分流（§9.4 R6）：4xx 不可重试→直接硬熔断；429→冷却不小于 Retry-After；
//	    5xx/网络/超时→正常递进 + full jitter。分类结果写入 LastError 同级的 Class 字段。
//	⑧ 硬熔断/冷却的手动重置入口（ResetCompactState）与只读状态快照（CompactStateSnapshot）。
//
// 说明: 本文件只做「编排」——真正的 LLMLingua/LLM 调用由调用方注入，便于选路与测试。
package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// CompactFn — LLMLingua-2 类删除式压缩函数（可空——未加载/不可用时传 nil）
type CompactFn func(ctx context.Context, text string) (string, error)

// SummarizeFn — LLM 结构化摘要函数（现有 6 段模板；可空——空且无 LLMLingua 则本次压缩判失败）
type SummarizeFn func(ctx context.Context, msgs []map[string]any) (string, error)

// compactHardTripStreak — 连续失败达到该次数即硬熔断（对齐 Claude Code 的 3 次）
const compactHardTripStreak = 3

// compactRecallPointerFmt — 摘要尾部召回指针模板（与 §4.2 逐字一致）
// 语义: around_id 取被压缩段的 from_id——session_search 读窗口可搜回该段
const compactRecallPointerFmt = "\n\n(可搜回:session_search(session_id=%s, around_id=%d))"

// compactCooldownSteps — 失败冷却阶梯（60s → 300s → 900s；超出取末档）
var compactCooldownSteps = []time.Duration{60 * time.Second, 300 * time.Second, 900 * time.Second}

// compactNow — 冷却计时时钟（测试可替换——验证 60/300/900 递增与到期恢复）
var compactNow = time.Now

// compactStateMu — 冷却状态 + journal 落盘互斥（进程内单写者）
var compactStateMu sync.Mutex

// ── 失败错误类型分流（§9.4 R6）────────────────────────────────────────
//
// 分类标签（写入 compactSessionFail.Class）:
//
//	"4xx"     —— 客户端/参数类错误（400/401/403/404/422…，429 除外）：不可重试 → 直接硬熔断
//	"429"     —— 限流：冷却取 max(full jitter base, Retry-After)
//	"5xx"     —— 服务端错误 / 网络 / 超时：正常递进 + full jitter（现状）
//	"unknown" —— 无法判定（含零值）：按 5xx 处理（正常递进）
const (
	compactClass4xx     = "4xx"
	compactClass429     = "429"
	compactClass5xx     = "5xx"
	compactClassUnknown = "unknown"
)

// CompactErrClass — 失败元信息（调用方/执行函数提供；零值=未知→按 5xx 处理）
type CompactErrClass struct {
	HTTPStatus int           // 0=未知；否则为 HTTP 状态码（如 429/403/500）
	RetryAfter time.Duration // 429 时的服务端要求（0=无）
}

// kind — 分类标签（供日志与持久化）
func (c CompactErrClass) kind() string {
	switch {
	case c.HTTPStatus == 429 || (c.HTTPStatus == 0 && c.RetryAfter > 0):
		return compactClass429
	case c.transient4xx():
		// 408/425/499 是「暂时性」4xx（超时/过早/客户端断开），不是请求本身错——按 5xx 递进重试，
		// 否则一次超时就把压缩永久熔断（Mr2109补：分流要按「该不该再试」而不是按状态码段）。
		return compactClass5xx
	case c.HTTPStatus >= 400 && c.HTTPStatus < 500:
		return compactClass4xx
	case c.HTTPStatus >= 500 && c.HTTPStatus < 600:
		return compactClass5xx
	default:
		return compactClassUnknown
	}
}

// nonRetryable — 不可重试错误（4xx 且非 429/非暂时性）→ 直接硬熔断，不等 3 次
func (c CompactErrClass) nonRetryable() bool {
	return c.HTTPStatus >= 400 && c.HTTPStatus < 500 && c.HTTPStatus != 429 && !c.transient4xx()
}

// transient4xx — 暂时性 4xx（可重试）：408 请求超时 / 425 过早 / 499 客户端断开。
// 与「请求本身错」（400/401/403/404/422）相反：重试有意义，故走递进退避而非直接熔断。
func (c CompactErrClass) transient4xx() bool {
	switch c.HTTPStatus {
	case 408, 425, 499:
		return true
	}
	return false
}

// hasRetryFloor — 需要套用「冷却不小于 Retry-After」下界（429 或显式带 Retry-After）
func (c CompactErrClass) hasRetryFloor() bool {
	return c.HTTPStatus == 429 || c.RetryAfter > 0
}

var (
	// reCompactHTTPStatus — 显式状态码："HTTP 429" / "status: 500" / "status_code=422" / "code 404"
	reCompactHTTPStatus = regexp.MustCompile(`(?i)\b(?:http(?:\s*status)?|status(?:\s*_?code)?|code)\b\s*[:=]?\s*([1-5]\d{2})\b`)
	// reCompactBareStatus — 裸 4xx/5xx 三位码（如 "429 Too Many Requests"、"摘要模型 500"）
	reCompactBareStatus = regexp.MustCompile(`\b([45]\d{2})\b`)
	// reCompactRetryAfter — "Retry-After: 30" / "retry_after=12.5"
	reCompactRetryAfter = regexp.MustCompile(`(?i)retry[-_ ]?after\b\s*[:=]?\s*(\d+(?:\.\d+)?)`)
	// reCompactRateLimitWord — 无状态码但明确限流措辞 → 归为 429
	reCompactRateLimitWord = regexp.MustCompile(`(?i)too many requests|rate[-_ ]?limit`)
)

// DefaultErrClass — 默认错误分类器：从 error 文本里抽 "HTTP 4xx/5xx"、"status: NNN"、
// 裸状态码、"Retry-After" 秒数与限流措辞。无法判定时返回零值（→ 按 5xx 处理）。
// 调用方若已知真实 HTTP 状态/Retry-After，可用 WithErrClass / WithErrClassifier 覆盖。
func DefaultErrClass(err error) CompactErrClass {
	var cls CompactErrClass
	if err == nil {
		return cls
	}
	msg := err.Error()
	// 1) Retry-After 秒数（可带小数）
	if m := reCompactRetryAfter.FindStringSubmatch(msg); len(m) == 2 {
		if secs, e := strconv.ParseFloat(m[1], 64); e == nil && secs > 0 {
			cls.RetryAfter = time.Duration(secs * float64(time.Second))
		}
	}
	// 2) HTTP 状态码（先显式，后裸码）
	code := 0
	if m := reCompactHTTPStatus.FindStringSubmatch(msg); len(m) == 2 {
		code, _ = strconv.Atoi(m[1])
	}
	if code == 0 {
		if m := reCompactBareStatus.FindStringSubmatch(msg); len(m) == 2 {
			code, _ = strconv.Atoi(m[1])
		}
	}
	// 3) 无限流码但措辞明确 → 429
	if code == 0 && reCompactRateLimitWord.MatchString(msg) {
		code = 429
	}
	cls.HTTPStatus = code
	return cls
}

// compactClassifyFn — 错误 → 失败元信息（可注入；默认 DefaultErrClass）
type compactClassifyFn func(error) CompactErrClass

// compactOptions — MaybeCompact 的可选入参聚合
type compactOptions struct {
	classify   compactClassifyFn
	trigger    string // T3.1：本次压缩的触发原因（闭集；空=未指定 ⇒ 按 force 推导）
	fixedSys   string // GAP-20261018-03：固定开销之一——会话 system prompt（调用方给）
	fixedTools string // GAP-20261018-03：固定开销之二——工具定义 JSON（调用方给）
	onStart    func() // 2026-10-24：**确定要压之后**才回调（传输层据此发 compacting 事件，✗ 不再无条件发）
}

// CompactOption — MaybeCompact 新增的「可选入参」：不改签名形态的扩展点（变参）。
type CompactOption func(*compactOptions)

// WithFixedOverhead — GAP-20261018-03：本次判据要扣掉的**固定开销**（sysPrompt + 工具定义 JSON）。
//
// 为什么由调用方传：两个来源都在调用处（chat_handlers 的 `SessionSystemPrompt(...)` 与
// `BuildToolsParam()`），压缩层拿不到会话、也不该去猜提示长什么样 ⇒ 传入而不是回读。
// 不传（或两个都空）⇒ 阈值与旧口径**逐字一致**（零回归：既有调用点一行都不用改）。
func WithFixedOverhead(sysPrompt, toolsJSON string) CompactOption {
	return func(o *compactOptions) {
		o.fixedSys = sysPrompt
		o.fixedTools = toolsJSON
	}
}

// WithOnStart — 2026-10-24（对话面缺陷修复）：**确定要压之后**才回调一次。
//
// 为什么需要它：`chat_handlers` 原先在调用 MaybeCompact **之前**就无条件 `writeSSE("compacting")`，
// 而 MaybeCompact 自己有三条早退路径（阈值不足 / 冷却内 / 无可压段）⇒ 每一轮对话 CLI 都打
// 「… 正在压缩历史」，压缩其实一次没发生。那条早退口径在本文件 T3.1 已写死（"确定要压之后才落
// compaction_started"），传输层却违背了它 ⇒ 这里给一个正式回调点，让事件与真实动作对齐。
func WithOnStart(fn func()) CompactOption {
	return func(o *compactOptions) {
		o.onStart = fn
	}
}

// resolveCompactOnStart — 取 onStart 回调（未传 ⇒ nil）。
func resolveCompactOnStart(opts []CompactOption) func() {
	o := compactOptions{}
	for _, fn := range opts {
		if fn != nil {
			fn(&o)
		}
	}
	return o.onStart
}

// resolveCompactOverhead — 取本次调用的固定开销（未传 ⇒ 空串 ⇒ 判据回落旧口径）
func resolveCompactOverhead(opts []CompactOption) (sysPrompt, toolsJSON string) {
	o := compactOptions{}
	for _, fn := range opts {
		if fn != nil {
			fn(&o)
		}
	}
	return o.fixedSys, o.fixedTools
}

// resolveCompactOverheadFor — 本次压缩真正要扣的固定开销。
//
// 调用方没给 sysPrompt 时（非流式路径在压缩点之后才组装系统提示，见 chat_handlers.go 的注释），
// 回落**会话冻结的系统提示** —— 那就是上一发真正发出去的 sysPrompt 字节。
//
// 为什么必须有这一层（#02 实测依据）：阈值 = 比例 × (ctx − system − tools − 输出预留 − 余量)，
// 而 system 实测就占 5,164 token（chat_obs prompt 分段，会话 chat_20261102_004441_72b2cd）——
// 32K 窗口的 16%。少扣这一块会让阈值判晚一大截，等于压缩永远慢半拍。
//
// 调用方给了 sysPrompt 就完全不动（调用方口径优先）。
func (s *ChatStore) resolveCompactOverheadFor(sessionID string, opts []CompactOption) (sysPrompt, toolsJSON string) {
	sysPrompt, toolsJSON = resolveCompactOverhead(opts)
	if strings.TrimSpace(sysPrompt) == "" && sessionID != "" {
		if frozen, _, _ := s.frozenPrompt(sessionID); strings.TrimSpace(frozen) != "" {
			sysPrompt = frozen
		}
	}
	return sysPrompt, toolsJSON
}

// WithErrClass — 直接注入失败元信息（调用方已从 HTTP 响应得知状态码/Retry-After 时用）
func WithErrClass(cls CompactErrClass) CompactOption {
	return func(o *compactOptions) {
		c := cls
		o.classify = func(error) CompactErrClass { return c }
	}
}

// WithErrClassifier — 注入自定义错误分类器（默认 DefaultErrClass；传 nil 视为默认）
func WithErrClassifier(fn func(error) CompactErrClass) CompactOption {
	return func(o *compactOptions) {
		if fn != nil {
			o.classify = fn
		}
	}
}

// resolveCompactClassify — 取本次调用的分类器（默认 DefaultErrClass）
func resolveCompactClassify(opts []CompactOption) compactClassifyFn {
	o := compactOptions{classify: DefaultErrClass}
	for _, fn := range opts {
		if fn != nil {
			fn(&o)
		}
	}
	if o.classify == nil {
		return DefaultErrClass
	}
	return o.classify
}

// WithTriggerReason — T3.1：显式声明本次压缩的触发原因（闭集见 CompactTrigger* 常量）。
//
// 为什么要这个扩展点：`force=true` 一条路要区分两种**完全不同**的事 ——
//   - 人工/接口主动压（manual）；
//   - 上游明确报「上下文超限」后的补救性压缩（error_recovery）。
//
// 两者在观测面上必须分得开（前者是"我们主动"，后者是"被逼的"，H1 的 trigger_reason 闭集里
// 各占一格）。非法/未知取值**忽略**（不编造、不落到事件里），退回默认推导。
func WithTriggerReason(reason string) CompactOption {
	return func(o *compactOptions) {
		switch reason {
		case CompactTriggerTokenBudget, CompactTriggerManual, CompactTriggerErrorRecovery:
			o.trigger = reason
		}
	}
}

// compactTriggerReasonOf — 本次压缩的触发原因（默认推导，写死）：
// 显式声明优先；否则 force ⇒ manual（强制压缩），非 force ⇒ token_budget（阈值）。
func compactTriggerReasonOf(force bool, opts []CompactOption) string {
	o := compactOptions{}
	for _, fn := range opts {
		if fn != nil {
			fn(&o)
		}
	}
	if o.trigger != "" {
		return o.trigger
	}
	if force {
		return CompactTriggerManual
	}
	return CompactTriggerTokenBudget
}

// compactObsFactsOf — T3.1：组装三态事件的公共事实（在**确定要压**之后、摘要调用**之前**调用一次）。
//
// 口径（写死，读侧据此复算）:
//   - tokens_before：**全部**活动消息按 compactMessageTokens 加总（与触发阈值同一估算器）
//   - kept/summarized ids：被摘要段 = compactMiddleSegment 的 ids；其余 = 保留段 ——
//     两者**互补且不重叠**，并集 = 本次入参的全部消息（这是事件可校验的不变式，用例 ⑤ 钉住）
//   - turns_summarized：被摘要段里 **role=user** 的条数（一轮以用户消息起算；纯 assistant 段 ⇒ 0）
//   - summarizer_model：取 MaybeCompact 的 model 入参 —— live 路径的摘要器
//     （SummarizeWithInfer(h.infer, id, se.Model)）用的就是同一个值，故同源；拿不到就缺席（omitempty）
func compactObsFactsOf(sessionID, model, trigger string, msgs []*Message, summarized []Message, ids []int64) compactObsFacts {
	f := compactObsFacts{
		Session:        sessionID,
		Model:          model,
		Trigger:        trigger,
		MessagesBefore: len(msgs),
		SummarizedIDs:  append([]int64{}, ids...),
	}
	inSummary := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		inSummary[id] = struct{}{}
	}
	f.KeptIDs = make([]int64, 0, len(msgs)-len(ids))
	for _, m := range msgs {
		t := compactMessageTokens(*m)
		f.TokensBefore += t
		if _, compressed := inSummary[m.ID]; compressed {
			continue
		}
		f.KeptIDs = append(f.KeptIDs, m.ID)
		f.KeptTokens += t
	}
	for _, m := range summarized {
		if m.Role == "user" {
			f.TurnsSummarized++
		}
	}
	return f
}

// compactSessionFail — 单会话压缩失败态（持久化结构）
type compactSessionFail struct {
	Streak    int     `json:"streak"`               // 连续失败次数（成功即清零）
	Until     float64 `json:"until"`                // 冷却到期时间（unix 秒；0=不在冷却）
	Disabled  bool    `json:"disabled"`             // 硬熔断标记（连续 3 次失败，或 4xx 直接熔断）
	Class     string  `json:"class,omitempty"`      // 错误分类（4xx/429/5xx/unknown）
	LastError string  `json:"last_error,omitempty"` // 最近一次失败原因
	UpdatedAt float64 `json:"updated_at"`           // 最近更新（unix 秒）
}

// compactJournalRecord — 召回指针 journal 记录（§4.2 逐字字段）
type compactJournalRecord struct {
	SessionID string  `json:"session_id"`
	FromID    int64   `json:"from_id"`
	ToID      int64   `json:"to_id"`
	SummaryID int64   `json:"summary_id"`
	At        float64 `json:"at"`
}

// compactCooldownFile — 冷却状态文件路径（statepath 每次调用读 env——测试隔离友好）
func compactCooldownFile() string { return statepath.File("compact_cooldown.json") }

// compactJournalFile — 召回指针 journal 文件路径
func compactJournalFile() string { return statepath.File("compact_journal.jsonl") }

// compactJitterRand — 抖动随机源（[0,1)；测试可注入固定值以保证确定性）
var compactJitterRand = rand.Float64

// compactCooldownBase — 按连续失败次数取冷却 base（不含 jitter）：1→60s，2→300s，≥3→900s
func compactCooldownBase(streak int) time.Duration {
	if streak <= 0 {
		return 0
	}
	if streak <= len(compactCooldownSteps) {
		return compactCooldownSteps[streak-1]
	}
	return compactCooldownSteps[len(compactCooldownSteps)-1]
}

// compactMaxCooldownBase — 冷却最大档 base（900s）——4xx 不可重试错误直接取该档
func compactMaxCooldownBase() time.Duration {
	return compactCooldownSteps[len(compactCooldownSteps)-1]
}

// compactJitter — full jitter（§9.4 R6 / Mr2109 2026-09-10）：random(0, base)。
// 打散「多个会话同时失败→同时重试→再次失败」的同步风暴；随机下界可为 0（下次请求即可再试）。
func compactJitter(base time.Duration) time.Duration {
	f := compactJitterRand()
	if f < 0 {
		f = 0
	}
	if f > 1 {
		f = 1
	}
	return time.Duration(float64(base) * f)
}

// compactCooldownFor — 按连续失败次数取冷却时长（分级 base + full jitter）
func compactCooldownFor(streak int) time.Duration {
	return compactJitter(compactCooldownBase(streak))
}

// compactInCooldown — 是否仍在冷却窗口内（now 为 unix 秒）
func compactInCooldown(f *compactSessionFail, now float64) bool {
	return f != nil && f.Until > now
}

// loadCompactCooldownLocked — 读冷却状态（调用方须持 compactStateMu）
func loadCompactCooldownLocked() map[string]*compactSessionFail {
	sessions := map[string]*compactSessionFail{}
	b, err := os.ReadFile(compactCooldownFile())
	if err != nil {
		return sessions // 无文件/读失败 → 空态（不阻断压缩）
	}
	var wrap struct {
		Sessions map[string]*compactSessionFail `json:"sessions"`
	}
	if json.Unmarshal(b, &wrap) != nil || wrap.Sessions == nil {
		return sessions
	}
	return wrap.Sessions
}

// saveCompactCooldownLocked — 原子写冷却状态（临时文件 + rename；调用方须持 compactStateMu）
func saveCompactCooldownLocked(sessions map[string]*compactSessionFail) error {
	if err := os.MkdirAll(statepath.Dir(), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(struct {
		Sessions map[string]*compactSessionFail `json:"sessions"`
	}{Sessions: sessions}, "", "  ")
	if err != nil {
		return err
	}
	final := compactCooldownFile()
	tmp := final + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, final)
}

// compactGetFail — 读某会话失败态（nil=无记录）
func compactGetFail(sessionID string) *compactSessionFail {
	compactStateMu.Lock()
	defer compactStateMu.Unlock()
	return loadCompactCooldownLocked()[sessionID]
}

// compactRecordFailure — 记一次压缩失败（连续次数 +1；按错误类型分流冷却 / 熔断）；返回**累计连续失败次数**。
//
// 分流规则（§9.4 R6）:
//   - cls.nonRetryable()（4xx 非 429）: 不可重试 → 直接硬熔断 Disabled，冷却取 full jitter 最大档 base（900s）；
//   - cls.hasRetryFloor()（429 或带 Retry-After）: 冷却 = max(full jitter base, Retry-After)；
//   - 其余（5xx/网络/超时/unknown）: 正常递进 + full jitter（现状不变）。
//
// 返回值（T3.1）：streak 供观测面写进 compaction_failed 的失败原文（与旧 OBS-4 行的 streak 同值）。
func compactRecordFailure(sessionID string, cause error, now float64, cls CompactErrClass) int {
	compactStateMu.Lock()
	defer compactStateMu.Unlock()
	sessions := loadCompactCooldownLocked()
	f := sessions[sessionID]
	if f == nil {
		f = &compactSessionFail{}
	}
	f.Streak++
	f.LastError = cause.Error()
	f.Class = cls.kind()
	f.UpdatedAt = now

	switch {
	case cls.nonRetryable():
		// 4xx（非 429）——不可重试：直接熔断，不必等 3 次；冷却取最大档 base
		d := compactJitter(compactMaxCooldownBase())
		f.Disabled = true
		f.Until = now + d.Seconds()
		log.Printf("⛔ session %s compaction failed: HTTP %d non-retryable error → circuit open (cooldown %s, streak %d) cause: %v",
			sessionID, cls.HTTPStatus, d, f.Streak, cause)
	default:
		d := compactCooldownFor(f.Streak) // 正常递进 + full jitter
		if cls.hasRetryFloor() && cls.RetryAfter > d {
			d = cls.RetryAfter // 429/Retry-After：冷却不小于服务端要求
		}
		f.Until = now + d.Seconds()
		switch {
		case f.Streak >= compactHardTripStreak:
			f.Disabled = true
			log.Printf("⛔ session %s compaction hard-breaker: %d consecutive failures — compaction disabled (cooldown %s, recovers on expiry or manual reset) cause: %v",
				sessionID, f.Streak, d, cause)
		case cls.kind() == compactClass429:
			log.Printf("⚠️ session %s compaction failure #%d (HTTP 429/Retry-After=%s) — entering cooldown %s: %v",
				sessionID, f.Streak, cls.RetryAfter, d, cause)
		default:
			log.Printf("⚠️ session %s compaction failure #%d — entering cooldown %s: %v", sessionID, f.Streak, d, cause)
		}
	}
	// OBS-4：压缩失败也落一行（失败不阻塞对话 ✓ 但必须可取证）
	obsCompact(sessionID, "threshold", 0, 0, 0, 0, "fail", fmt.Sprintf("%v (streak=%d)", cause, f.Streak), false)
	sessions[sessionID] = f
	if err := saveCompactCooldownLocked(sessions); err != nil {
		log.Printf("⚠️ failed to persist compaction cooldown state: %v", err)
	}
	return f.Streak
}

// compactClearFail — 压缩成功 → 清该会话失败态（连续计数归零）
func compactClearFail(sessionID string) {
	compactStateMu.Lock()
	defer compactStateMu.Unlock()
	sessions := loadCompactCooldownLocked()
	if _, ok := sessions[sessionID]; !ok {
		return
	}
	delete(sessions, sessionID)
	if err := saveCompactCooldownLocked(sessions); err != nil {
		log.Printf("⚠️ failed to persist compaction cooldown state: %v", err)
	}
}

// compactClearTripLocked — 冷却已到期 → 清硬熔断标记（保留 streak 以便继续递增）
func compactClearTripLocked(sessions map[string]*compactSessionFail, sessionID string) {
	if f := sessions[sessionID]; f != nil && f.Disabled {
		f.Disabled = false
	}
}

// compactAppendJournal — 追加一条召回指针记录（jsonl，O_APPEND）
func compactAppendJournal(rec compactJournalRecord) {
	compactStateMu.Lock()
	defer compactStateMu.Unlock()
	if err := os.MkdirAll(statepath.Dir(), 0o755); err != nil {
		log.Printf("⚠️ failed to create recall-pointer journal directory: %v", err)
		return
	}
	b, err := json.Marshal(rec)
	if err != nil {
		log.Printf("⚠️ failed to serialize recall-pointer journal: %v", err)
		return
	}
	f, err := os.OpenFile(compactJournalFile(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		log.Printf("⚠️ failed to open recall-pointer journal: %v", err)
		return
	}
	defer f.Close()
	if _, err := f.Write(append(b, '\n')); err != nil {
		log.Printf("⚠️ failed to write recall-pointer journal: %v", err)
	}
}

// compactMiddleSegment — 计算待压缩中间段：首 CompactProtectFirstN 条保留，
// 尾段按 **token 预算**（tailTokens）从尾累加保留；tailTokens<=0 ⇒ 回落旧口径（尾 CompactProtectLastN 条）。
func compactMiddleSegment(msgs []*Message, tailTokens int) ([]Message, []int64) {
	n := len(msgs)
	// ★ 2026-11-25：首段也按 token 预算（首条必留）——旧「首 3 条」无上限，
	// 一条 13 万 token 的巨型消息会把整本预算吃掉（实测 J1 因此不达标）。
	headTok := 0
	if tailTokens > 0 {
		headTok = tailTokens
		if headTok > 10_000 {
			headTok = 10_000
		}
	}
	start := compactHeadStart(msgs, headTok)
	end := n - CompactProtectLastN
	if tailTokens > 0 {
		// ★ 尾段预算再受「历史总量一半」约束：否则短会话（总量 9k < 下限 10k）会被整本保护、
		//   永远压不动——那又是一次「少而小 ⇒ 不可压」。任何会话至少留一半可压。
		total := 0
		for _, m := range msgs {
			total += compactMessageTokens(*m)
		}
		if half := total / 2; half > 0 && tailTokens > half {
			tailTokens = half
		}
	}
	if tailTokens > 0 {
		acc := 0
		end = n
		for end > start+1 {
			tok := compactMessageTokens(*msgs[end-1])
			if acc+tok > tailTokens {
				break
			}
			acc += tok
			end--
		}
		if end >= n {
			end = n - 1 // 尾段至少留最后一条（不许把「最近一轮」也压掉）
		}
	}
	// ★ 2026-11-25：布局合法性 —— 摘要（assistant）后面必须接非 assistant。
	// 否则重建后会以连续 ≤2 条 assistant 结尾，上游直接 400：
	//   "Cannot have 2 or more assistant messages at the end of the list"（实测真压就栽在这）。
	// 做法：把尾段起点往前挪，直到 tail 的第一条不是 assistant（多留几条原文，宁多勿非法）。
	if end > n {
		end = n
	}
	// ① 中段最后一条（msgs[end-1]）不能是 assistant —— 摘要请求以 assistant 结尾会被引擎 400 拒收。
	for end > start+1 && msgs[end-1].Role == "assistant" {
		end--
	}
	// ② 只处理一种布局：尾段恰好 1 条且是 assistant ⇒ 摘要(assistant)与它相邻，重建后结尾两条 assistant。
	//    ✗ 不要写成「尾首是 assistant 就一路往前挪」——那会把约束消息也移出中段，
	//    导致「守卫应回滚」类判据失前提（实测撞 3 条）。
	if end == n-1 && n-1 >= start+1 && msgs[n-1].Role == "assistant" {
		end = n - 2
	}
	if start >= end {
		return nil, nil // 没得压
	}
	src := make([]Message, 0, end-start)
	ids := make([]int64, 0, end-start)
	for i := start; i < end; i++ {
		src = append(src, *msgs[i])
		ids = append(ids, msgs[i].ID)
	}
	return src, ids
}

// compactDropMessages — 从待压段里剔除约束承载消息（src 与 ids 并行，剔同下标）。
func compactDropMessages(src []Message, ids []int64, drop map[int64]bool) ([]Message, []int64) {
	if len(drop) == 0 {
		return src, ids
	}
	outSrc := make([]Message, 0, len(src))
	outIDs := make([]int64, 0, len(ids))
	for i := range src {
		if drop[src[i].ID] {
			continue
		}
		outSrc = append(outSrc, src[i])
		outIDs = append(outIDs, ids[i])
	}
	return outSrc, outIDs
}

// compactPrunedSnapshot — 记录待压段每条消息的「发送版」原值（回滚还原用）。
func compactPrunedSnapshot(src []Message) map[int64]string {
	out := make(map[int64]string, len(src))
	for i := range src {
		out[src[i].ID] = src[i].Pruned
	}
	return out
}

// activeSummaryIDs — 当前仍 active 的旧摘要 id（不含 keepID），供回滚还原。
func (s *ChatStore) activeSummaryIDs(sessionID string, keepID int64) []int64 {
	rows, err := s.db.Query(
		`SELECT id FROM messages WHERE session_id = ? AND active = 1 AND id <> ?
		   AND content LIKE '【历史摘要】%' ORDER BY id`, sessionID, keepID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err == nil {
			out = append(out, id)
		}
	}
	return out
}

// rollbackCompaction — 撤销本次压缩的全部落盘（恢复软归档/剪除，删除本次摘要）。
//
// 只用于「压后约束校验不等」这一条路：宁可这次不压，也不许把约束弄丢着落盘。
func (s *ChatStore) rollbackCompaction(sessionID string, archived []int64, summaryID int64, oldSummaries []int64, pruned map[int64]string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range archived {
		if _, err := tx.Exec("UPDATE messages SET active = 1, compacted = 0 WHERE id = ? AND session_id = ?", id, sessionID); err != nil {
			return err
		}
	}
	for _, id := range oldSummaries {
		// 压缩·06：回滚要把 superseded 一起清掉，否则旧摘要「复活成 active 但仍标 superseded」。
		if _, err := tx.Exec("UPDATE messages SET active = 1, compacted = 0, superseded = 0 WHERE id = ? AND session_id = ?", id, sessionID); err != nil {
			return err
		}
	}
	for id, pc := range pruned {
		if _, err := tx.Exec("UPDATE messages SET pruned_content = ? WHERE id = ? AND session_id = ?", pc, id, sessionID); err != nil {
			return err
		}
	}
	if summaryID > 0 {
		if _, err := tx.Exec("DELETE FROM messages_fts WHERE rowid = ?", summaryID); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM messages WHERE id = ? AND session_id = ?", summaryID, sessionID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// compactJoinText — 中间段拼成删除式压缩输入文本（带角色前缀——保留对话脉络）
func compactJoinText(src []Message) string {
	var b strings.Builder
	for _, m := range src {
		b.WriteString(m.Role)
		b.WriteString(": ")
		b.WriteString(m.Content)
		b.WriteString("\n")
	}
	return b.String()
}

// compactSourceMaps — 中间段 → []map[string]any（role/content——供注入的 SummarizeFn 使用）
func compactSourceMaps(src []Message) []map[string]any {
	out := make([]map[string]any, 0, len(src))
	for _, m := range src {
		out = append(out, map[string]any{"role": m.Role, "content": m.Content})
	}
	return out
}

// MaybeCompact — 压缩单一入口（丙批 §4.2）
// 返回 did=true 表示本次确实执行了压缩（软归档 + 摘要 + journal 均已落盘）。
// 返回 err 仅表示「本次压缩尝试失败」（触发冷却），不代表调用方请求失败——调用方可忽略或记日志。
//
// 参数:
//   - model: 用于阈值计算（CompactTriggerTokens）
//   - msgs:  会话活动消息（时间正序）
//   - lingua: LLMLingua-2 删除式压缩（可空）
//   - sum:    LLM 结构化摘要（可空）
//   - force: 手动触发/上下文超限——无视冷却一次
//   - opts:  可选入参（变参，不改原签名形态）：如 WithErrClass / WithErrClassifier 注入失败元信息
func (s *ChatStore) MaybeCompact(ctx context.Context, sessionID, model string, msgs []*Message,
	lingua CompactFn, sum SummarizeFn, force bool, opts ...CompactOption) (bool, error) {

	// 会话级压缩锁（沿用旧路径——压缩中防并发双压）
	if _, loaded := s.compactLocks.LoadOrStore(sessionID, struct{}{}); loaded {
		return false, nil
	}
	defer s.compactLocks.Delete(sessionID)

	// 阈值判断（压缩·02）：阈值 = (ctx − system − tools − 预留输出) × 比例。
	// 固定开销逐路解析（调用方 WithFixedOverhead → 会话冻结提示）⇒ 解析不出时由
	// compactThresholdReadout 用保守下限代算并告警，**✗ 按 0 算**（那正是旧算式的错）。
	fixedSys, fixedTools := s.resolveCompactOverheadFor(sessionID, opts)
	ro := CompactThresholdFor(model, fixedSys, fixedTools) // 每次判定一行 🧮（含告警）
	// ★ 2026-11-25 治本：加入引擎真值。实测 last_prompt_tokens=125,537 已超阈值 109,587，
	//   但本地只估 msgs（≈54k）⇒ 连续 below_threshold，压缩永不触发。真值取自会话行（覆盖写）。
	promptTruth := 0
	if se, serr := s.GetSession(sessionID); serr == nil && se != nil {
		promptTruth = se.LastPromptTokens
	}
	if !compactOverThresholdWithTruth(msgs, ro.Threshold, promptTruth) {
		return false, nil
	}

	now := float64(compactNow().Unix())

	// 冷却 / 硬熔断闸门
	fail := compactGetFail(sessionID)
	if !force && compactInCooldown(fail, now) {
		if fail != nil && fail.Disabled {
			log.Printf("⛔ session %s compaction hard-breaker active (%d consecutive failures, cooled until %.0f) — skipping", sessionID, fail.Streak, fail.Until)
		}
		return false, nil
	}
	// 冷却已到期（或 force 旁路）→ 清硬熔断标记，给一次干净的重试机会（streak 保留以继续递增）
	if fail != nil && !compactInCooldown(fail, now) {
		compactStateMu.Lock()
		sessions := loadCompactCooldownLocked()
		compactClearTripLocked(sessions, sessionID)
		_ = saveCompactCooldownLocked(sessions)
		compactStateMu.Unlock()
	}

	src, ids := compactMiddleSegment(msgs, CompactTailTokens(model))
	if len(src) == 0 || len(ids) == 0 {
		return false, nil
	}

	// T3.2：**即将被压掉的那段里的硬约束先入册** —— 否则"压缩吃掉一条 must_survive"这件事在
	// 首次提示检查之前发生（首轮即超阈值的会话）时，我们连它存在都不知道（关键用例的前提）。
	// 只登记、不改变压缩语义：不重注入、不改摘要、不阻断（观测面铁律①）。
	indexConstraints(sessionID, msgs)

	// #09b 约束守卫：登记表里的 must_survive 条目不进压缩段（不折、不摘、不删）。
	// 三态：无约束 ⇒ 照旧压；有约束且保住 ⇒ 正常完成；有约束但丢了 ⇒ 回滚 + 报错。
	guard := newConstraintCompactGuard(sessionID, msgs)
	if guard != nil {
		src, ids = compactDropMessages(src, ids, guard.skipIDs)
		log.Printf("🔒 压缩保留约束 %d 条（session %s · 跳过 %d 条承载消息）", guard.kept, sessionID, len(guard.skipIDs))
		if len(src) == 0 || len(ids) == 0 {
			// 处理段全是约束承载消息 ⇒ 本次没有可压的东西（不落任何压缩态）
			return false, nil
		}
	}

	// 压缩·04：**边界快照在此拍定** —— 摘要（下面的 sum(...)，2–4 分钟）之前，之后 ids 不再重算。
	// 期间新到的消息 id 一律大于 boundary.ToID ⇒ 落库时被区间守卫挡在 SQL 里（MarkCompactedRange）。
	boundary, berr := CompactBoundaryOf(ids)
	if berr != nil {
		log.Printf("⛔ session %s 压缩边界不成立：%v（拒压，未写任何数据）", sessionID, berr)
		return false, berr
	}
	boundary.Watermark = CompactWatermark(msgs) // 「期间新到」的分界：拍边界那一刻库内最大 active id
	// 摘要输入与 id 集必须同长，否则「摘要只盖快照区间」这句就不成立
	if len(src) != len(ids) {
		berr = fmt.Errorf("chat: 压缩段与 id 集不同长（src %d · ids %d）—— 拒压", len(src), len(ids))
		log.Printf("⛔ session %s %v", sessionID, berr)
		return false, berr
	}
	fromID, toID := boundary.FromID, boundary.ToID

	// 压缩·04：**边界快照的读侧事实在压缩前算一次**（压缩后 active 已翻、摘要已插 ⇒ 只剩此刻能算）。
	// 这里只做纯读（拼 sha256 / 取尾巴起点），不改变任何后续判定。
	preFingerprint := CompactFingerprint(msgs)
	preMessageCount := len(msgs)
	keptTailFromID := compactKeptTailFromID(msgs, ids)

	// T3.1：**确定要压**之后才落 compaction_started —— 阈值不足/冷却内/无可压段三条早退路径
	// 都在上面返回了 ⇒ 一条 compaction 事件都不会落（这是本族事件的防误报底线，用例 ③ 钉住）。
	// 事实块在起点算（终态时库里已被改过：软归档 + 插入摘要 ⇒ 只有此刻的布局才是"压缩前"）。
	if fn := resolveCompactOnStart(opts); fn != nil {
		fn() // ★ 只有走到这里才是「真的开始压」——所有早退路径都已返回
	}
	facts := compactObsFactsOf(sessionID, model, compactTriggerReasonOf(force, opts), msgs, src, ids)
	h := obsCompactionStart(facts)

	// 选路: LLMLingua-2 优先
	var summary string
	var callErr error // 注入函数（压缩/摘要）返回的真实错误——供错误类型分流
	if lingua != nil {
		out, lerr := lingua(ctx, compactJoinText(src))
		switch {
		case lerr != nil:
			callErr = lerr
			log.Printf("⚠️ session %s LLMLingua-2 compression failed, falling back to LLM summary: %v", sessionID, lerr)
		case strings.TrimSpace(out) == "":
			log.Printf("⚠️ session %s LLMLingua-2 returned empty — falling back to LLM summary", sessionID)
		default:
			summary = strings.TrimSpace(out)
		}
	}

	// 回退: LLM 结构化摘要
	llmSummary := false // T3.1：摘要是否来自**结构化摘要器**（决定 field_coverage 能不能判——删除式压缩不是结构化的）
	var err error
	if summary == "" {
		if sum == nil {
			err = fmt.Errorf("chat: compaction failed — LLMLingua-2 unavailable and no summarizer injected")
		} else {
			// ★ 压缩·06：先取本会话最新一份旧摘要，作为「重写底稿」拼进摘要器输入。
			//   为什么不能只靠 src：旧摘要常落在保护头部（compactMiddleSegment 之外），不进 src
			//   就会被新摘要彻底丢掉（要点失传）；而把多份旧摘要并列塞进 src 又是叠加（token 膨胀）。
			sumIn := compactSourceMaps(src)
			if oldID, oldText := s.LatestActiveSummaryText(sessionID, 0); oldText != "" {
				sumIn = withPriorSummary(sumIn, oldID, oldText)
			}
			summary, err = sum(ctx, sumIn)
			if err != nil {
				callErr = err // 摘要错误为终判错误——覆盖 lingua 的错误
				summary = ""
			} else {
				summary = strings.TrimSpace(summary)
				llmSummary = summary != ""
			}
		}
	}

	if err != nil || summary == "" {
		if err == nil {
			err = fmt.Errorf("chat: compaction returned an empty summary")
		}
		// 错误类型分流：优先用注入函数返回的真实错误；否则用本地合成错误（未知→按 5xx 处理）
		classSrc := err
		if callErr != nil {
			classSrc = callErr
		}
		cls := resolveCompactClassify(opts)(classSrc)
		streak := compactRecordFailure(sessionID, err, now, cls)
		// T3.1：终态 = failed（与旧 OBS-4 行的 fail_reason 同文本，含 streak）——**不落 completed**
		h.failed(fmt.Sprintf("%v (streak=%d)", err, streak))
		return false, err
	}

	// 成功 → 清失败态 + 软归档 + 召回指针
	compactClearFail(sessionID)

	// 回滚前提：剪除前先记下每条的"发送版"原值（约束校验失败时要逐字节还原）。
	prunedBefore := compactPrunedSnapshot(src)
	// Phase 1: 剪除中间段旧工具结果（沿用旧语义）
	if perr := s.PruneOldToolResults(sessionID, src); perr != nil {
		h.failed(perr.Error()) // 终态 = failed：摘要有了但布局没落地 ⇒ 不能报 completed（否则事件流说谎）
		return false, perr
	}
	// 压缩·04 写面：软归档**只按边界快照**落库（active=0, compacted=1 —— 软归档语义不变）。
	// 区间 [boundary.FromID, boundary.ToID] 之外的行 SQL 层碰不到；行数不符/边界外被改 ⇒ 整笔回滚，
	// 这里再把上面已做的剪除（只动 pruned_content，content 从没被改）一并还原。
	affected, arrived, merr := s.MarkCompactedRange(sessionID, boundary)
	if merr != nil {
		if rbErr := s.rollbackCompaction(sessionID, nil, 0, nil, prunedBefore); rbErr != nil {
			log.Printf("⛔ session %s 边界守卫未过后回滚剪除失败（需人工介入）: %v", sessionID, rbErr)
		}
		log.Printf("⛔ session %s 压缩边界守卫未过：%v（本次不落任何压缩态）", sessionID, merr)
		h.failed(merr.Error())
		return false, merr
	}
	log.Printf("📸 压缩边界 %d..%d（%d 条）· 期间新到 %d 条不参与", boundary.FromID, boundary.ToID, affected, arrived)
	// 摘要插在被压缩段首条之前 + 尾部召回指针
	pointer := fmt.Sprintf(compactRecallPointerFmt, sessionID, fromID)
	inserted := summary + pointer
	// ★ #08：摘要安检 —— 摘要是一条**指令通道**。命中祈使/注入形态 **不拦入库、不改正文**：
	//   只打 suspect 标记（messages.suspect = summary_injection），发送面（api historyMsg /
	//   chatMessageToReq）据此把摘要降级为引用块。原「命中即整行剔除」已废止：删行会丢取证原文，
	//   也会让 obs 的 summary_sha256 与生成时对不上。
	sg := ScanSummary(inserted)
	if sg.Hit() {
		log.Printf("🛡 摘要安检命中 %d 条 · 降级为引用块（session %s · %v · 行 %v）",
			len(sg.Hits), sessionID, sg.Hits, sg.Lines)
	}
	// ★ #07：摘要入库前脱敏 —— 工具输出里的真令牌不许跟着摘要进 chat.db（凭据五不进）。
	if redacted, n := RedactSecrets(inserted); n > 0 {
		log.Printf("🔒 session %s 摘要脱敏 %d 处（凭据未入库）", sessionID, n)
		inserted = redacted
	}
	summaryID, ierr := s.InsertSummaryMidFlagged(sessionID, inserted, fromID, sg.Suspect())
	if ierr != nil {
		h.failed(ierr.Error())
		return false, ierr
	}
	// #06 之前先记下将被替换的旧摘要 id —— 约束校验失败时它们也要一起还原（含 superseded）。
	oldSummaryIDs := s.activeSummaryIDs(sessionID, summaryID)
	// 落在本次压缩区间里的旧摘要会先被 MarkCompactedRange 标成 active=0 ⇒ activeSummaryIDs 看不到它；
	// 补上「尚未标 superseded」的那批（含刚被区间归档的），日志与回滚才不会漏。
	oldSummaryIDs = mergeIDs(oldSummaryIDs, s.pendingSummaryIDs(sessionID, summaryID))
	// ★ #06 摘要替换制：只留最新一份 —— 旧摘要统一软归档（active=0 / compacted=1 / superseded=1），
	//   行与 content 一个字节都不删；发送面（GetActiveMessages）另有 newestSummaryOnly 兜底。
	if n, oerr := s.MarkOldSummariesCompacted(sessionID, summaryID); oerr != nil {
		log.Printf("⚠️ session %s 旧摘要标记失败（不影响本次压缩）: %v", sessionID, oerr)
	} else if n > 0 {
		for _, oid := range oldSummaryIDs {
			log.Printf(summaryReplaceLogFmt, oid, summaryID)
		}
		if len(oldSummaryIDs) == 0 {
			log.Printf("⚠️ session %s %d 条旧摘要已标 superseded，但未能取回旧 id", sessionID, n)
		}
	}
	// ★ #09b：压缩提交后逐条自检 —— 约束集前后必须相等；不等 ⇒ 告警 + 回滚（不落盘）+ 报错。
	if guard != nil {
		v := s.verifyConstraintGuard(sessionID, guard)
		if len(v.LostIDs) == 0 && v.RegistryEqual {
			log.Printf("✅ session %s 压缩后约束校验：登记 %d 条 · 压前在场 %d 条 · 压后在场 %d 条 ⇒ 逐条相等",
				sessionID, len(guard.registry), v.BeforePresent, v.AfterPresent)
		} else {
			log.Printf("⚠️ session %s 压缩后约束校验不等（登记表相等=%v · 压前在场 %d · 压后在场 %d · 丢失 %v）⇒ 回滚本次压缩",
				sessionID, v.RegistryEqual, v.BeforePresent, v.AfterPresent, v.LostIDs)
			if v.Err != nil {
				log.Printf("⚠️ session %s 约束校验读盘失败（按丢失处理）: %v", sessionID, v.Err)
			}
			if rbErr := s.rollbackCompaction(sessionID, ids, summaryID, oldSummaryIDs, prunedBefore); rbErr != nil {
				log.Printf("⛔ session %s 约束回滚失败（需人工介入）: %v", sessionID, rbErr)
			}
			rerr := fmt.Errorf("chat: 压缩后 must_survive 约束丢失 %d 条 %v —— 已回滚本次压缩、不落盘", len(v.LostIDs), v.LostIDs)
			streak := compactRecordFailure(sessionID, rerr, now, resolveCompactClassify(opts)(rerr))
			h.failed(fmt.Sprintf("%v (streak=%d, rolled_back)", rerr, streak))
			return false, rerr
		}
	}
	// ★ #09 原观测保留：压后若仍有 must_survive 不在上下文就告警（下一轮由提示检查重注入）。
	// #09b 的守卫通过后这行一般不会响；它兜的是"压前就已缺失"的存量，不再静默。
	if obs := s.CheckConstraintsAfterCompaction(sessionID); len(obs.MustSurviveMissingIDs) > 0 {
		log.Printf("⚠️ session %s 压缩后 %d 条硬约束不在上下文（下一轮将重注入）：%v",
			sessionID, len(obs.MustSurviveMissingIDs), obs.MustSurviveMissingIDs)
	}
	// 压缩·04：**边界快照落一行**（只增不改的审计面）。
	// 落点选在这里而不是摘要一插完就写：上面 #09b 的约束自检失败会**回滚本次压缩**，
	// 回滚了就不该留「压过」的快照 ⇒ 必须在所有回滚路径之后。
	// ★ best-effort：写失败只记日志，**不改变**本次压缩的结论（压缩成功优先于审计）。
	if serr := s.InsertCompactSnapshot(CompactSnapshot{
		SessionID:       sessionID,
		At:              now,
		TriggerReason:   facts.Trigger,
		PreFingerprint:  preFingerprint,
		PreMessageCount: preMessageCount,
		DroppedIDs:      append([]int64{}, ids...),
		KeptTailFromID:  keptTailFromID,
		SummaryRowID:    summaryID,
		TokensUsed:      facts.TokensBefore,
		TokensAvail:     ro.Avail,
	}); serr != nil {
		log.Printf("⚠️ session %s 压缩边界快照落库失败（不影响本次压缩）: %v", sessionID, serr)
	}
	compactAppendJournal(compactJournalRecord{
		SessionID: sessionID, FromID: fromID, ToID: toID, SummaryID: summaryID, At: now,
	})
	log.Printf("✅ session %s compaction done: messages %d..%d → summary #%d (%d chars, source %s)",
		sessionID, fromID, toID, summaryID, len([]rune(summary)), compactSummarySource(lingua))
	// OBS-4（v2.5.10 前置档②）：结构化一行，供长跑批量分析。
	obsCompact(sessionID, "threshold", 0, 0, len([]rune(summary)), 0, "ok", "", false) // 耗时本现场不可得 ⇒ 0（omitempty=未知）
	// T3.1：终态 = completed —— 传**实际插入库里的那段文本**（正文 + 召回指针），
	// 因此 summary_sha256 对的就是库里那条摘要消息（去掉「【历史摘要】」前缀后逐字可复算）。
	h.completed(summary, inserted, llmSummary)
	return true, nil
}

// compactSummarySource — 标注摘要来源（日志用）
func compactSummarySource(lingua CompactFn) string {
	if lingua != nil {
		return "LLMLingua-2/LLM"
	}
	return "LLM"
}

// ResetCompactState — 清该会话压缩冷却与硬熔断（供 UI「重置压缩熔断」按钮/运维）。
//
// 语义：删除该会话的失败态（内存态 + 落盘 compact_cooldown.json），删净后该会话可立即重试。
// 幂等：无记录时直接返回 nil。返回错误仅当落盘失败。
func ResetCompactState(sessionID string) error {
	compactStateMu.Lock()
	defer compactStateMu.Unlock()
	sessions := loadCompactCooldownLocked()
	if _, ok := sessions[sessionID]; !ok {
		return nil // 无失败态即无需重置
	}
	delete(sessions, sessionID)
	if err := saveCompactCooldownLocked(sessions); err != nil {
		return err
	}
	log.Printf("♻️ session %s compaction cooldown/hard-breaker manually reset", sessionID)
	return nil
}

// ResetCompactSession — 兼容旧入口：等价 ResetCompactState（忽略落盘错误，仅记日志）。
//
// Deprecated: 新代码请用 ResetCompactState（可拿到落盘错误）。
func ResetCompactSession(sessionID string) {
	if err := ResetCompactState(sessionID); err != nil {
		log.Printf("⚠️ failed to persist compaction cooldown state: %v", err)
	}
}

// CompactStateSnapshot — 会话压缩状态只读查询（给 UI/运维看：冷却中？熔断？剩多少秒？）。
//
// 返回:
//   - inCooldown: 是否仍在冷却窗口内（Until > now）；
//   - disabled:   当前「生效中」的硬熔断（持久化的 Disabled 且仍在冷却窗口内）——
//     冷却到期后本入口报 false，因 MaybeCompact 会在下次尝试时自动清除熔断标记；
//   - untilUnix:  冷却到期 unix 秒（无记录=0）；
//   - streak:     连续失败次数（无记录=0）。
func CompactStateSnapshot(sessionID string) (inCooldown bool, disabled bool, untilUnix float64, streak int) {
	f := compactGetFail(sessionID)
	if f == nil {
		return false, false, 0, 0
	}
	inCooldown = compactInCooldown(f, float64(compactNow().Unix()))
	return inCooldown, f.Disabled && inCooldown, f.Until, f.Streak
}

// IsContextLimitError — provider 明确返回「上下文超限」判定（调用方可据此传 force=true 无视冷却一次）
func IsContextLimitError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, kw := range []string{
		"context length", "context_length_exceeded", "maximum context", "context window",
		"too many tokens", "reduce the length", "exceed", "上下文超限", "超过上下文", "上下文长度",
	} {
		if strings.Contains(msg, strings.ToLower(kw)) {
			return true
		}
	}
	return false
}
