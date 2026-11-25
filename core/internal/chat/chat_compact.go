// chat_compact.go — v2.5.7 对话上下文压缩（C4——借鉴 Hermes 参数：threshold 0.5 / protect_last_n 20 / protect_first_n 3）
// 策略: 历史超阈值时——保留首 3 条 + 尾 20 条——中间旧消息调网关 /v1/context/compact 生成摘要
// 摘要插在保留段之后（role=system——对话模板 system 须开头——llama-server Jinja 要求 system 唯一且在开头）
// 注: llama-server 要求 system 唯一且在开头——摘要用 role=user 的【历史摘要】标记（兼容多轮）

package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/compress"
	"github.com/Mr2109/zerg-swarm/core/internal/tracectx"
)

// 压缩参数（Hermes config.yaml 实测——2026-08-29——threshold 0.5/protect_last_n 20/protect_first_n 3）
// 触发口径（压缩·02 · 2026-11-05 修订）：**可用窗口 × 比例**
//
//	可用窗口 avail = ctx − system − tools − 输出预留 − 安全余量
//	触发阈值       = avail × 比例（ZERG_COMPACT_RATIO，缺省 0.5）
//
// ✗ 不再是「ctx × 50%」：system 提示与工具 schema 每轮都占位置，把它们算进「可写史」
// 会让触发点偏晚（实测 system 5,164 token + tools 2,168 token 已经从 32K 窗口里拿走 7.3K）。
// 四个量各有真源（见 compactThresholdReadout）：ctx 取档案/环境 > 注册表；
// system 取会话冻结提示；tools 取 BuildToolsParam（真正发出去的那份）；输出预留/余量是策略常量。
// 任一项取不到 ⇒ 走保守下限 + ⚠️ 日志（✗ 静默按 0 —— 按 0 就是把窗口算大）。
const (
	CompactThresholdRatio = 0.5  // 缺省阈值比例（**可用窗口** × 0.5；运行期旋钮 ZERG_COMPACT_RATIO 可覆写）
	CompactProtectLastN   = 20   // 保护最近 N 条
	CompactProtectFirstN  = 3    // 保护最早 N 条
	CompactMinMessages    = 30   // 常规消息数门槛（**辅助条件**，✗ 不再是一票否决——见 ShouldCompact）
	CompactMinWindow      = 2000 // 触发下限（窗口再小也不低于此）
	// CompactHardMinMessages — 极低拦截线（GAP-20261018-02）：少于 6 条一律不压（防首轮就压）。
	// 条数只用来「防频繁压」，✗ 不当「token 已超也不压」的否决票：20 条 20K token 的会话
	// 照样该压（旧判据 `len < 30 ⇒ return false` 正是这条病）。
	CompactHardMinMessages = 6
)

// compactModelCtxs — 模型→上下文窗口注册表（main 启动时从 fleet.yaml 构建）
// 未注册模型默认 example-35b-v2 262144（Mr2109默认）
var compactModelCtxs = map[string]int{
	"example-35b-v2": 262144,
	"example-35b": 262144,
	// ★ 2026-11-24 实读部署注册表纠正：~/agent/agent_models.yaml 的 Qwen3.8-27B 是
	//   `-c 262144 --reasoning-budget 26214` 起的（原写 32768 是旧部署残留）。
	//   窗口记小 8 倍 ⇒ 压缩触发线被压到 ~16k，长任务会被过早压缩、丢上下文。
	"Qwen3.8-27B": 262144,
	"qwen3.8-27b": 262144,
	// ★ 2026-11-17（Mr2109 定）：原来写的是 "gemma-12B": 8192 —— 全队没有这台模型（实读
	// `zerg agent ls`：Mr2109 有 gemma-4-26B，edge-node 无 gemma 系），是条死常量。按实际部署改为
	// gemma-4-26B = 262144（源：~/agent/agent_models.yaml:30 的 `-c 262144`）。
	"gemma-4-26B": 262144,
}

// RegisterModelCtx — 注册模型上下文窗口（main 启动时从 fleet.yaml 调）
func RegisterModelCtx(model string, ctx int) {
	if ctx > 0 {
		compactModelCtxs[model] = ctx
	}
}

// CompactTriggerTokens — 计算模型的实际压缩触发阈值（比例 + 活跃窗口 + 下限）
func CompactTriggerTokens(model string) int {
	return compactTriggerTokensFor(model, "", "")
}

// CompactFixedOverheadFloor — 有效预算下限（GAP-20261018-03）。
// 固定开销扣完若不足此值 ⇒ 回落到此值（✗ 不产出负数/零），调用方记 warning。
const CompactFixedOverheadFloor = 2048

// 压缩·02（2026-11-05）—— 阈值按「可用窗口」算：固定开销与预留输出必须先扣掉。
//
//	可用窗口 avail    = ctx − system_tokens − tools_tokens − 预留输出
//	触发阈值 threshold = avail × 比例（ZERG_COMPACT_RATIO，缺省 0.5）
//
// 实测（2026-11-05）：system 提示 5,164 token、工具定义（zerg + doc_search）2,168 token。
// 旧算式 ctx×0.5 把这两块当成「可对话空间」⇒ 32K 模型实际只剩 21,336 token 可写史，
// 旧阈值却仍按 16,384 判 —— 这就是「看着没到阈值、已经超窗」的根因。
const (
	// CompactOutputReserveTokens — 预留输出（正文 + 思考）——✗ 属于可用窗口，判定前先扣。
	CompactOutputReserveTokens = 4096
	// CompactSafetyMarginTokens — 安全余量（压缩·02④）：判定 → 发请求之间还会追加
	// 工具回执/系统注入；且估算器与引擎 tokenizer 有残差（实测会话
	// chat_20261102_004441_72b2cd：同一份 system 估算 4,564 / 引擎 5,164 ⇒ 低估 11.6%）。
	// 1K 余量≈把这段残差和一轮追加兜住。运行期旋钮 ZERG_COMPACT_MARGIN（0 ≤ 余量 < ctx）。
	CompactSafetyMarginTokens = 1024
	// CompactUnknownSystemFloor — system 提示**算不出**时的保守下限（实测 5,164 ⇒ 取 5,120）。
	// ✗ 按 0 算：按 0 等于高估可用窗口，正是旧算式的病。
	CompactUnknownSystemFloor = 5120
	// CompactUnknownToolsFloor — 工具定义**算不出**时的保守下限（实测 2,168 ⇒ 取 2,048）。
	CompactUnknownToolsFloor = 2048
	// compactDefaultCtx — ctx 三处都取不到时的默认窗口（Mr2109 定 262144）。
	// 取到它必定打 ⚠️：默认值不是「真值」，只是没有更坏的选择。
	compactDefaultCtx = 262144
)

// compactSafetyMargin — 安全余量旋钮（压缩·02④）：env ZERG_COMPACT_MARGIN。
// 合法区间 [0, ctx)；非法 ⇒ 回落缺省并告警（✗ 静默按 0 会把窗口算大）。
func compactSafetyMargin(ctx int) int {
	raw := strings.TrimSpace(os.Getenv("ZERG_COMPACT_MARGIN"))
	if raw == "" {
		return CompactSafetyMarginTokens
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 || (ctx > 0 && v >= ctx) {
		log.Printf("⚠️ ZERG_COMPACT_MARGIN=%q 非法（要求 0 ≤ 余量 < ctx=%d）⇒ 回落缺省 %d",
			raw, ctx, CompactSafetyMarginTokens)
		return CompactSafetyMarginTokens
	}
	return v
}

// compactCtxFor — ctx 真源（压缩·02）：档案/环境（事实）> 注册表（声明）> 默认（降级）。
// 返回来源标签，最终写进告警行 —— 运维要能看出这次判定用的是哪把尺子。
func compactCtxFor(model string) (int, string) {
	if ctx, src := chatCtxWindowFor(model); ctx > 0 {
		return ctx, src
	}
	if ctx := compactModelCtxs[model]; ctx > 0 {
		return ctx, "注册表"
	}
	return compactDefaultCtx, "默认"
}

// compactThresholdRatio — 比例旋钮（压缩·02）：env ZERG_COMPACT_RATIO。
// 合法区间 (0,1)；非法 ⇒ 回落 CompactThresholdRatio 并告警（✗ 静默按非法值算）。
func compactThresholdRatio() float64 {
	raw := strings.TrimSpace(os.Getenv("ZERG_COMPACT_RATIO"))
	if raw == "" {
		return CompactThresholdRatio
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || !(v > 0 && v < 1) {
		log.Printf("⚠️ ZERG_COMPACT_RATIO=%q 非法（要求 0<比例<1）⇒ 回落缺省 %.2f", raw, CompactThresholdRatio)
		return CompactThresholdRatio
	}
	return v
}

// CompactThresholdReadout — 一次阈值判定的完整读数（压缩·02）。
type CompactThresholdReadout struct {
	Ctx       int      // 模型上下文窗口（来源见 CtxSrc）
	CtxSrc    string   // ctx 来源：环境 / 档案(事实) / 注册表 / 默认
	System    int      // system 提示 token（算不出 ⇒ 保守下限）
	SystemSrc string   // 会话冻结提示 / 保守下限
	Tools     int      // 工具定义 token（算不出 ⇒ 保守下限）
	ToolsSrc  string   // 调用方 / 对话工具面 / 保守下限
	Out       int      // 输出预留 token（= 发送面真实 max_tokens 上限）
	Margin    int      // 安全余量 token
	Ratio     float64  // 判定时生效的比例
	Avail     int      // 可用窗口 = Ctx − System − Tools − Out − Margin
	Threshold int      // 触发阈值 = Avail × Ratio（≥ CompactMinWindow）
	Floored   bool     // 可用窗口触底（ctx 扣完不足下限）
	Warnings  []string // 算不出 / 触底告警（✗ 静默按 0）
}

// Line — 每次判定的单行观测格式（压缩·02 验收格式，逐字对齐）：
//
//	📐 压缩阈 <n> = 可用 <A> × <比例>（ctx=<c> system=<s> tools=<t> out=<o> 余量=<m>）
func (r CompactThresholdReadout) Line() string {
	return fmt.Sprintf("📐 压缩阈 %d = 可用 %d × %g（ctx=%d system=%d tools=%d out=%d 余量=%d）",
		r.Threshold, r.Avail, r.Ratio, r.Ctx, r.System, r.Tools, r.Out, r.Margin)
}

// compactOutputReserve — 输出预留真值（压缩·02③）：与发送面**同一把尺子**。
//
// 发送面（chatBudgetFor）给单轮输出留的是 chatBudgetReserve(ctx) = ctx×10%（下限 2048），
// 再被 chatBudgetOutCeiling 封顶。压缩侧要预留的就是这块「本轮可能写满的输出」，
// 不是拍一个 4K：4K 在 262K 窗口上只占 1.6%，一轮长思考 + 长正文就能吃掉。
// CompactOutputReserveTokens 作为**下限**保留（小窗口不因 10% 缩水到不够写正文）。
func compactOutputReserve(ctx int) int {
	out := chatBudgetReserve(ctx)
	if out < CompactOutputReserveTokens {
		out = CompactOutputReserveTokens
	}
	if out > chatBudgetOutCeiling {
		out = chatBudgetOutCeiling
	}
	return out
}

// compactToolsJSONResolver — 工具定义真身（BuildToolsParam 序列化）。
// 测试可替换以造「算不出」态（压缩·02 ③）。
var compactToolsJSONResolver = CompactFixedOverheadToolsJSON

// compactThresholdReadout — **纯函数**：按「可用窗口」算一次阈值（不打日志）。
//
// 四个量的真源（压缩·02）：
//
//	ctx     ← 环境 ZERG_CHAT_CTX_TOKENS > 卵档案 ctx_window（事实）> 注册表 > 默认（⚠️）
//	system  ← 会话冻结提示原文（调用方传入）；空 ⇒ 保守下限 5,120 + ⚠️
//	tools   ← 本轮真发出去的工具 schema；空 ⇒ 包内 BuildToolsParam 反查；再空 ⇒ 下限 2,048 + ⚠️
//	out     ← chatBudgetReserve(ctx) 封顶 chatBudgetOutCeiling（发送面同一公式）
//
// 算不出 ⇒ 用保守下限代算并记 warning，**✗ 默认为 0**：
// 按 0 算等于高估可用窗口，正是旧算式「没到阈值就撞窗」的根因。
func compactThresholdReadout(model, sysPrompt, toolsJSON string) CompactThresholdReadout {
	ctx, ctxSrc := compactCtxFor(model)
	r := CompactThresholdReadout{Ctx: ctx, CtxSrc: ctxSrc, Out: compactOutputReserve(ctx), Ratio: compactThresholdRatio()}
	r.Margin = compactSafetyMargin(ctx)
	if ctxSrc == "默认" {
		r.Warnings = append(r.Warnings, fmt.Sprintf(
			"ctx 未标定（模型 %q 无环境/档案/注册）⇒ 按默认 %d 判（✗ 默认值不是真值）", model, ctx))
	}

	if strings.TrimSpace(sysPrompt) != "" {
		r.System = estimateTokens(sysPrompt)
		r.SystemSrc = "会话提示"
	} else {
		r.System = CompactUnknownSystemFloor
		r.SystemSrc = "保守下限"
		r.Warnings = append(r.Warnings, fmt.Sprintf(
			"system 提示算不出 ⇒ 按保守下限 %d token 扣（✗ 不按 0）", CompactUnknownSystemFloor))
	}

	toolsSrc := toolsJSON
	if strings.TrimSpace(toolsSrc) == "" {
		toolsSrc = compactToolsJSONResolver()
		r.ToolsSrc = "对话工具面"
	} else {
		r.ToolsSrc = "调用方"
	}
	if strings.TrimSpace(toolsSrc) != "" {
		r.Tools = estimateTokens(toolsSrc)
	} else {
		r.Tools = CompactUnknownToolsFloor
		r.ToolsSrc = "保守下限"
		r.Warnings = append(r.Warnings, fmt.Sprintf(
			"工具定义算不出 ⇒ 按保守下限 %d token 扣（✗ 不按 0）", CompactUnknownToolsFloor))
	}

	r.Avail = ctx - r.System - r.Tools - r.Out - r.Margin
	if r.Avail < CompactFixedOverheadFloor {
		r.Avail = CompactFixedOverheadFloor
		r.Floored = true
		r.Warnings = append(r.Warnings, fmt.Sprintf(
			"可用窗口触底（ctx %d − system %d − tools %d − out %d − 余量 %d < 下限 %d）⇒ 按下限 %d 判",
			ctx, r.System, r.Tools, r.Out, r.Margin, CompactFixedOverheadFloor, CompactFixedOverheadFloor))
	}

	r.Threshold = int(float64(r.Avail) * r.Ratio)
	if r.Threshold < CompactMinWindow {
		r.Threshold = CompactMinWindow
	}
	if r.Threshold > r.Avail {
		r.Threshold = r.Avail
	}
	return r
}

// CompactThresholdFor — 压缩阈值的**唯一真源**（压缩·02）：每次判定打一行 📐 + 逐条告警。
func CompactThresholdFor(model, sysPrompt, toolsJSON string) CompactThresholdReadout {
	r := compactThresholdReadout(model, sysPrompt, toolsJSON)
	log.Printf("%s", r.Line())
	for _, w := range r.Warnings {
		log.Printf("⚠️ 压缩阈值：%s", w)
	}
	return r
}

// compactTriggerTokensFor — 触发阈值：可用窗口 × 比例，再套下限（压缩·02）。
//
// ✗ 没有「两个参数都为空 ⇒ 回落 ctx×ratio」的旧兼容路径了：那条路径等价于
// 「system/tools 静默按 0 算」，正是本单要治的病。算不出就走保守下限并告警。
func compactTriggerTokensFor(model string, sysPrompt, toolsJSON string) int {
	return compactThresholdReadout(model, sysPrompt, toolsJSON).Threshold
}

// compactOverThresholdPtrWithOverhead — 指针切片版判据（压缩·02）：阈值由调用方算好，
// 这里只负责「解引用 + 条数闸门 + 用量比较」，✗ 各调用方各写一份。
func compactOverThresholdPtrWithOverhead(msgs []*Message, trigger int) bool {
	if len(msgs) < CompactHardMinMessages {
		return false
	}
	out := make([]Message, len(msgs))
	for i, m := range msgs {
		out[i] = *m
	}
	return compactOverThresholdWithOverhead(out, trigger)
}

// compactOverThresholdWithTruth — 判定"是否超阈值"，**同时**看引擎真值与本地估算。
//
// 2026-11-25 实测病态：同一轮引擎报 prompt_tokens=125,537（已超阈值 109,587），
// 但本函数此前只看 msgs 估算（≈54k）⇒ 连续 below_threshold，压缩永远不触发。
// 真值优先：真值 ≥ 阈值即判超（含 system 提示 + 工具 schema，估算拿不到这部分）。
func compactOverThresholdWithTruth(msgs []*Message, trigger, promptTokens int) bool {
	if trigger > 0 && promptTokens >= trigger {
		return true
	}
	return compactOverThresholdPtrWithOverhead(msgs, trigger)
}

// CompactTriggerTokensWithOverhead — 对外入口：扣固定开销后的触发阈值（供观测/测试直接读）。
func CompactTriggerTokensWithOverhead(model, sysPrompt, toolsJSON string) int {
	return compactTriggerTokensFor(model, sysPrompt, toolsJSON)
}

// chatCompactReq — 压缩请求体
type chatCompactReq struct {
	SessionID string        `json:"session_id"`
	Messages  []interface{} `json:"messages"`
}

// ShouldCompact — 判断历史是否需要压缩。
//
// 判据（GAP-20261018-02 后的口径）：
//
//	条数 < CompactHardMinMessages(6)        ⇒ 不压（极低拦截线：防首轮就压）
//	其余一切（含 6 ≤ 条数 < 30）            ⇒ **只看 token 估算是否超阈值**
//
// 为什么不再拿 30 条一票否决：旧判据 `len(msgs) < 30 ⇒ return false` 让「条数少但每条很长」
// 的会话（真机：一条 read 回执 20K、20 条就把 ctx 顶满）永远压不动 —— 条数多的确是一种形态，
// 但它只是「会话够长」的充分条件，不是必要条件。
// CompactMinMessages(30) 保留为**辅助条件**：达到它时行为与旧版完全一致（照按 token 判）；
// 未达到它也不再否决，只由 CompactHardMinMessages 兜住「刚开局」那一档。
func ShouldCompact(msgs []Message, model string) bool {
	if len(msgs) < CompactHardMinMessages {
		return false
	}
	return compactOverThreshold(msgs, model)
}

// ShouldCompactWithOverhead — 扣掉固定开销（sysPrompt + 工具定义）后的判据（GAP-20261018-03）。
//
// 空参数**不再**回落「旧口径」：system 空 ⇒ 保守下限、tools 空 ⇒ 包内反查工具面，
// 与 ShouldCompact 走同一把尺子（压缩·02）。固定开销的**来源**由调用方给
// （chat_handlers 拿 SessionSystemPrompt + BuildToolsParam）—— ✗ 不在本层猜。
func ShouldCompactWithOverhead(msgs []Message, model, sysPrompt, toolsJSON string) bool {
	if len(msgs) < CompactHardMinMessages {
		return false
	}
	return compactOverThresholdWithOverhead(msgs, compactTriggerTokensFor(model, sysPrompt, toolsJSON))
}

// ShouldCompactPtr — 指针版（Store 返回 []*Message）
func ShouldCompactPtr(msgs []*Message, model string) bool {
	if len(msgs) < CompactHardMinMessages {
		return false
	}
	out := make([]Message, len(msgs))
	for i, m := range msgs {
		out[i] = *m
	}
	return compactOverThreshold(out, model)
}

// ShouldCompactPtrWithOverhead — 指针版 + 固定开销（空参数 ⇒ 保守下限，不再回落旧口径）
func ShouldCompactPtrWithOverhead(msgs []*Message, model, sysPrompt, toolsJSON string) bool {
	if len(msgs) < CompactHardMinMessages {
		return false
	}
	out := make([]Message, len(msgs))
	for i, m := range msgs {
		out[i] = *m
	}
	return compactOverThresholdWithOverhead(out, compactTriggerTokensFor(model, sysPrompt, toolsJSON))
}

// estimateTokens — 包内保留名（调用点不动），**实现统一到 compress.EstimateTokens**（全仓唯一估算器）。
//
// 旧实现（2026-09-05 起）：中文按 0.7 字/token（= 1.43 token/字）、其余按 4 字符/token，
// 且把**非汉字的非 ASCII（emoji / 假名 / 全角）算成 ASCII** ⇒ 与压缩预算那把尺子不同源：
// 同一段 200 字中文这里算 285、compress 算 200 ⇒ 压缩阈值 / 上下文预算跟着飘（本单要治的病）。
// 统一后读数变化（都是**估算值**，阈值算式一个字没动）：CJK 200 字 285→200、中英混排 53→41、
// emoji「测试🙂😀」2→4（旧实现把 emoji 漏算成 ASCII —— 旧口径的缺陷，不是新口径的回退）。
func estimateTokens(s string) int {
	return compress.EstimateTokens(s)
}

// compactMessageTokens — 单条消息计入压缩阈值的 token 估算（内容 + 工具调用）。
//
// 触发判定（compactOverThreshold）与观测（T3.1 事件的 tokens_before/tokens_after）**共用**它
// ⇒ 事件里的 token 数与阈值同一口径，可直接对照（离阈值还有多远不必再换算）。
//
// ★ 2026-11-10（task-1794116303002373000）：不再计入 reasoning。
// 阈值问的是「下一轮要重发多少」—— 思考流不重发（只存在于当轮响应里，历史带着也不会送回去），
// 把它算进历史用量 ⇒ 每轮都高估，且高估量随思考长度漂移。
// 思考量仍须可观测 ⇒ 走 compactReasoningTokens 单列（只供观测，不进判据）。
func compactMessageTokens(m Message) int {
	n := estimateTokens(m.Content)
	if m.ToolCalls != "" {
		n += estimateTokens(m.ToolCalls)
	}
	return n
}

// compactReasoningTokens — 单条消息的思考流 token（只供观测，不进阈值判据）。
func compactReasoningTokens(m Message) int {
	if m.Reasoning == "" {
		return 0
	}
	return estimateTokens(m.Reasoning)
}

// compactOverThreshold — token 估算超阈值（P4-39 含工具 JSON——2026-09-05 用 estimateTokens）
func compactOverThreshold(msgs []Message, model string) bool {
	return compactOverThresholdWithOverhead(msgs, CompactTriggerTokens(model))
}

// compactOverThresholdWithOverhead — 与给定阈值比较（阈值由调用方算好——判据与阈值同源）。
//
// GAP-20261018-03：阈值这一侧已按「ctx − 固定开销」缩过，用量这一侧仍是**只数消息**
// （固定开销不重复计：它是每轮都发的常量，不是可压的会话内容）。
func compactOverThresholdWithOverhead(msgs []Message, trigger int) bool {
	total := 0
	for _, m := range msgs {
		total += compactMessageTokens(m) // 与观测同一估算器（见 compactMessageTokens 注释）
	}
	return float64(total) > float64(trigger)
}

// CompactFixedOverheadToolsJSON — 压缩阈值扣的「工具定义」那一半（JSON 文本）。
//
// 取 BuildToolsParam()（**真正发出去的那份**：L0 常驻 + zerg 唯一 CLI 工具）——
// ✗ 只取 ChatZergToolParam 一个：那会漏掉其余 L0 工具的 schema，固定开销被低估。
// 序列化失败 ⇒ 空串（调用方据此只扣 sysPrompt，✗ 不拿半截 JSON 当开销）。
func CompactFixedOverheadToolsJSON() string {
	b, err := json.Marshal(BuildToolsParam())
	if err != nil {
		return ""
	}
	return string(b)
}

// CompactBudgetReadout — 只读读数（观测面用）：ctx / 固定开销 / 可用窗口 / 阈值。
//
// 四个数一起给出，是为了让「阈值为什么降了」在日志里可核（不是靠换算）。
// 压缩·02 起与 CompactThresholdFor **同一算式**：fixed = system + tools，budget = 可用窗口
// （已扣输出预留与安全余量）。空参数 ⇒ 保守下限 + 工具面反查（✗ 不再有 fixed=0 的老口径）。
func CompactBudgetReadout(model, sysPrompt, toolsJSON string) (ctx, fixed, budget, threshold int) {
	r := compactThresholdReadout(model, sysPrompt, toolsJSON)
	return r.Ctx, r.System + r.Tools, r.Avail, r.Threshold
}

// compactSystemPrompt — P4-39 T3: 结构化摘要模板（6 段——Hermes 8 段简化——小模型按结构生成可靠）
const compactSystemPrompt = `你是对话摘要器——把对话压缩为结构化中文摘要。要求:
1. 保留精确值（文件路径/命令/数字/名称/错误信息）——不编造
2. 按以下结构输出:

## Goal
用户想达成什么

## Progress
- 已完成: 
- 进行中: 
- 阻塞: 

## Key Decisions
重要决策及原因

## Relevant Files
相关文件及说明

## Next Steps
下一步

## Critical Context
精确值/错误信息/配置细节

如果提供了【已有摘要】——请**整体重写一份**：吸收旧摘要里仍成立的要点（已完成项归入 Progress，精确值/错误信息原样保留），补进本轮新进展；**不得**把旧摘要原文并列拼接或叠加输出，新摘要必须自身完整、可单独阅读。`

// compactResponseFormat — 摘要的受约束解码形状（六段 = 提示词里那六个 `## ` 段）。
//
// 为什么用它（§九 M6「结构性输出不许靠提示词约定」· §二十一 第 11 条「全仓 `response_format` = 0 文件」）：
// 摘要的段名是**契约**（下游按段名取值），而段名今天只写在 `compactSystemPrompt` 的文本里 ⇒
// 模型少写一段、改名一段，下游只会「取不到值」，且看不出来是模型的问题。
// 这里把同一组段名**同时**放进 `response_format`（结构面）与提示词（文本面）⇒ 两边同源。
//
// 兼容口径（诚实说明）：`response_format` 是 OpenAI 兼容面的**可选**成员 ——
// 支持 `json_schema` 的服务端会强约束；不支持的服务端按未知成员忽略（本函数**不**改请求的其余部分，
// 也不在客户端做「服务端不支持就报错」的判 —— 那是 §十二 待拍项，本版只保证**请求面**有落点）。
func compactResponseFormat() map[string]any {
	return map[string]any{
		"type": "json_schema",
		"json_schema": map[string]any{
			"name":   "zerg_compaction_summary",
			"strict": true,
			"schema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"goal":           map[string]any{"type": "string"},
					"progress":       map[string]any{"type": "string"},
					"key_decisions":  map[string]any{"type": "string"},
					"relevant_files": map[string]any{"type": "string"},
					"next_steps":     map[string]any{"type": "string"},
					"critical_context": map[string]any{
						"type": "string",
					},
				},
				"required":             []string{"goal", "progress", "key_decisions", "relevant_files", "next_steps", "critical_context"},
				"additionalProperties": false,
			},
		},
	}
}

// CompactRequest — P4-39 T3: 本地调摘要模型（/v1/chat/completions + 结构化模板——不走网关 compact 端点——模板可控）
// T4 / 压缩·06: 存在旧摘要（【历史摘要】消息）→ **只带最新一份**，指示「整体重写一份」（吸收而非拼接）
func CompactRequest(ctx context.Context, gatewayURL, authToken, sessionID, model string, msgs []Message) (string, error) {
	// 中间段转 chat messages（保持 role/content——摘要要理解对话脉络）
	chatMsgs := make([]map[string]any, 0, len(msgs)+3)
	chatMsgs = append(chatMsgs, map[string]any{"role": "system", "content": compactSystemPrompt})
	// T4 / 压缩·06：查找旧摘要（【历史摘要】开头消息）—— 只取**最新一份**当重写底稿。
	// 为什么只取一份：多份旧摘要并列喂模型 = 摘要叠加 ⇒ token 膨胀 + 口径冲突（本轮要治的正是这个）。
	var prior string
	for _, m := range msgs {
		if strings.HasPrefix(m.Content, "【历史摘要】") && len(m.Content) > 30 {
			prior = m.Content // 后写覆盖 ⇒ 留下最新一份
		}
	}
	if prior != "" {
		chatMsgs = append(chatMsgs, map[string]any{"role": "system",
			"content": "【已有摘要内容如下，请整体重写一份（吸收其要点，不得并列拼接/叠加）】\n" +
				strings.TrimPrefix(prior, "【历史摘要】")})
	}
	chatMsgs = append(chatMsgs, map[string]any{"role": "system", "content": "【待压缩对话】"})
	for _, m := range msgs {
		if strings.HasPrefix(m.Content, "【历史摘要】") {
			continue // 旧摘要不是本次压缩源
		}
		chatMsgs = append(chatMsgs, map[string]any{"role": m.Role, "content": m.Content})
	}

	chunks := splitForCompact(chatMsgs, compactChunkLimit)
	if len(chunks) <= 1 {
		return compactOnce(ctx, gatewayURL, authToken, sessionID, model, chatMsgs)
	}
	parts := make([]string, 0, len(chunks))
	for _, ck := range chunks {
		s, err := compactOnce(ctx, gatewayURL, authToken, sessionID, model, ck)
		if err != nil {
			return "", err
		}
		parts = append(parts, s)
	}
	mergeMsgs := []map[string]any{
		{"role": "system", "content": compactSystemPrompt},
		{"role": "user", "content": "【分块摘要】下面是同一段历史的各块摘要。请合并成一份，吸收要点，✗ 逐块拼接：\n" + strings.Join(parts, "\n---\n")},
	}
	return compactOnce(ctx, gatewayURL, authToken, sessionID, model, mergeMsgs)
}

// probeEngineNCtx 取引擎真实上下文窗口（llama-server 的 /props）。
//
// 取不到 ⇒ (0,false)：调用方沿用常数并标【预算未知】（✗ 拿默认值冒充真值）。
func probeEngineNCtx(ctx context.Context, gatewayURL, authToken string) (int, bool) {
	if strings.TrimSpace(gatewayURL) == "" {
		return 0, false
	}
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, "GET", strings.TrimRight(gatewayURL, "/")+"/props", nil)
	if err != nil {
		return 0, false
	}
	if authToken != "" {
		req.Header.Set("Authorization", "Bearer "+authToken)
	}
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Do(req)
	if err != nil {
		return 0, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return 0, false
	}
	var props struct {
		NCtx                      int `json:"n_ctx"`
		DefaultGenerationSettings struct {
			NCtx int `json:"n_ctx"`
		} `json:"default_generation_settings"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&props); err != nil {
		return 0, false
	}
	if props.DefaultGenerationSettings.NCtx > 0 {
		return props.DefaultGenerationSettings.NCtx, true
	}
	if props.NCtx > 0 {
		return props.NCtx, true
	}
	return 0, false
}

func compactOnce(ctx context.Context, gatewayURL, authToken, sessionID, model string, chatMsgs []map[string]any) (string, error) {
	// 按输入字符量给 max_tokens：合并调用输入短但内容长，写死 3000 会把尾巴切掉。
	totalChars := 0
	for _, m := range chatMsgs {
		if s, ok := m["content"].(string); ok {
			totalChars += len([]rune(s))
		}
	}
	mt := totalChars / 2
	// 基准上限 8000：思考型模型的 thinking token 也吃 max_tokens，实测 3000 会让合并调用
	// 在写完之前就 length（于是摘要被打【截断】）。
	if mt < 8000 {
		mt = 8000
	}
	if mt > 8000 {
		mt = 8000
	}

	// ★ 2026-11-09（GAP-20261109-09 之后同一片现场 · GAP-20261109-03）：
	//   上面的 8000 是**拍脑袋常数**，从不看引擎真实 n_ctx。实测连做四次大压缩
	//   （每块 prompt 15k–24k tokens）之后引擎报 503。改为：
	//     max_tokens = min(8000, n_ctx − 本次 prompt 估算 − 余量)
	//   n_ctx 取不到 ⇒ 沿用 8000，并明确打一行「预算未知」（✗ 假装知道）。
	if nCtx, ok := probeEngineNCtx(ctx, gatewayURL, authToken); ok {
		promptEst := totalChars / 2 // 与输出侧同一套估算（中文≈1 字/token 的保守折算）
		const reserve = 512         // 给 chat 模板 / 特殊 token 留余量
		budget := nCtx - promptEst - reserve
		if budget < 512 {
			budget = 512 // 再小就没有摘要意义了；宁可短也别让引擎 400
		}
		if budget < mt {
			log.Printf("[compact] 预算按引擎 n_ctx 收窄：n_ctx=%d prompt估算=%d ⇒ max_tokens %d → %d",
				nCtx, promptEst, mt, budget)
			mt = budget
		}
	} else {
		log.Printf("[compact] ⚠ 预算未知：取不到引擎 n_ctx，沿用常数 max_tokens=%d（【预算未知】）", mt)
	}
	payload, _ := json.Marshal(map[string]any{
		"model":       model,
		"messages":    chatMsgs,
		"max_tokens":  mt,
		"temperature": 0.3,
		// 受约束解码（§九 M6 · §二十一 第 11 条）：摘要的形状是**固定六段**，
		// 靠提示词约定等于把结构性输出押在模型心情上 ⇒ 在**实现面**用
		// `response_format` 把六段锁成必填字段。服务端支持则强约束，不支持则忽略
		// （`response_format` 是 OpenAI 兼容面的**可选**成员，不是必需成员）。
		"response_format": compactResponseFormat(),
	})

	req, err := http.NewRequestWithContext(ctx, "POST", gatewayURL+"/v1/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("chat: failed to build compaction request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if authToken != "" {
		req.Header.Set("X-Auth-Token", authToken)
	}
	// T1.6 传播：压缩调用（本地摘要模型）同样是这条链上的一跳 ⇒ 带 traceparent + 会话 baggage。
	tracectx.Propagate(req.Header, nil, sessionID, tracectx.ReplayMarked())
	client := &http.Client{Timeout: compactCallTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("chat: compaction call failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fullResp, _ := io.ReadAll(resp.Body)
		if j, jerr := json.Marshal(map[string]any{"payload": string(payload), "resp": string(fullResp)}); jerr == nil {
			_ = os.WriteFile("/tmp/compact-400.json", j, 0o644)
		}
		// 降级重试：引擎在「消息数 × json_schema」上会拒（实测 400 Failed to initialize samplers）
		// ⇒ 去掉 response_format 再试一次；成功则标注【降级】，✗ 静默当正常交付（不伪装受约束解码）。
		if resp.StatusCode == http.StatusBadRequest {
			p2, _ := json.Marshal(map[string]any{
				"model":       model,
				"messages":    chatMsgs,
				"max_tokens":  mt,
				"temperature": 0.3,
			})
			req2, err2 := http.NewRequestWithContext(ctx, "POST", gatewayURL+"/v1/chat/completions", bytes.NewReader(p2))
			if err2 == nil {
				req2.Header.Set("Content-Type", "application/json")
				if authToken != "" {
					req2.Header.Set("X-Auth-Token", authToken)
				}
				if resp2, err3 := (&http.Client{Timeout: compactCallTimeout}).Do(req2); err3 == nil {
					defer resp2.Body.Close()
					b2, _ := io.ReadAll(resp2.Body)
					if resp2.StatusCode == http.StatusOK {
						var obj2 struct {
							Choices []struct {
								Message struct {
									Content string `json:"content"`
								} `json:"message"`
							} `json:"choices"`
						}
						if e2 := json.Unmarshal(b2, &obj2); e2 == nil && len(obj2.Choices) > 0 && obj2.Choices[0].Message.Content != "" {
							s2 := strings.TrimSpace(obj2.Choices[0].Message.Content)
							if len([]rune(s2)) >= 50 {
								return "【降级】本节摘要由无约束解码生成（引擎 400 降级重试）\n" + s2, nil
							}
						}
					}
				}
			}
		}
		b, _ := io.ReadAll(io.LimitReader(bytes.NewReader(fullResp), 1024))
		return "", fmt.Errorf("chat: compaction returned %d: %s", resp.StatusCode, string(b))
	}
	raw, _ := io.ReadAll(resp.Body)
	var obj struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			PromptTokens int `json:"prompt_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return "", fmt.Errorf("chat: failed to parse compaction response: %w", err)
	}
	if len(obj.Choices) == 0 || obj.Choices[0].Message.Content == "" {
		return "", fmt.Errorf("chat: compaction returned an empty summary")
	}
	summary := strings.TrimSpace(obj.Choices[0].Message.Content)
	if obj.Choices[0].FinishReason == "length" {
		summary = "【截断】本次调用触到 max_tokens 上限，摘要尾部可能缺失\n" + summary
	}
	if dumpPath := os.Getenv("ZERG_SUMMARY_DUMP"); dumpPath != "" {
		rec := map[string]any{
			"ts":            time.Now().Format(time.RFC3339),
			"segs_in":       len(chatMsgs),
			"usage_prompt":  obj.Usage.PromptTokens,
			"finish_reason": obj.Choices[0].FinishReason,
			"body_len":      len([]rune(summary)),
			"body_head400":  head400(summary),
		}
		if b, err := json.Marshal(rec); err == nil {
			if f, e := os.OpenFile(dumpPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); e == nil {
				_, _ = f.Write(append(b, '\n'))
				_ = f.Close()
			}
		}
	}
	if len([]rune(summary)) < 50 {
		return "", fmt.Errorf("chat: summary too short (%d chars) — treated as failure", len([]rune(summary)))
	}
	return summary, nil
}

// CompactTailTokens —— 尾段保护预算（token）：clamp(ctx×2.5%, 10_000, 25_000)，且 ≤ ctx/2。
//
// 为什么要按 token 而不是按条数（2026-11-25 · 实测）：条数口径下「尾 20 条」在长会话里
// 可能就是 15 万 token ⇒ 尾段把整本历史保护住，压完仍超目标 ⇒ 永远 compression_exhausted
// （实测 194757 token 的历史连跑 8 轮全 exhausted、compact-log 0 行）。
// ctx 取不到 ⇒ 返回 0，调用方回落条数口径（无信息就不假装知道）。
func CompactTailTokens(model string) int {
	ctx, _ := chatCtxWindowFor(model)
	if ctx <= 0 {
		// ★ 取不到 ctx 也要按 token 保尾：回落到**下限 10k**（并受 total/2 约束），
		//   ✗ 不许返回 0 —— 那会掉回「尾 20 条」，在长会话里就是 14 万 token 全被保护
		//   （实测：197813 token 的会话只释放 53432，J1 不达标）。
		return 10_000
	}
	t := int(float64(ctx) * 0.025)
	if t < 10_000 {
		t = 10_000
	}
	if t > 25_000 {
		t = 25_000
	}
	if t > ctx/2 {
		t = ctx / 2
	}
	return t
}

// CompactHeadTokens —— 首段保护预算（token）：首条**永远保留**，第 2 条起只在预算内保留。
//
// 为什么首段也要有上限（2026-11-25 实测）：旧口径「首 3 条」无 token 上限，一条 13 万 token 的
// 巨型消息就吃掉整本预算 ⇒ 197,813 的会话压完仍有 144,381（J1 要求 ≤ 98,906），照样超。
// 取值与尾段同量级：有 ctx 用 clamp(ctx×2.5%,5k,10k)，取不到用 10k。
func CompactHeadTokens(model string) int {
	ctx, _ := chatCtxWindowFor(model)
	if ctx <= 0 {
		return 10_000
	}
	t := int(float64(ctx) * 0.025)
	if t < 5_000 {
		t = 5_000
	}
	if t > 10_000 {
		t = 10_000
	}
	return t
}

// compactHeadStart —— 首段保留到第几条：首条必留，之后按 token 预算。
// headTokens<=0 ⇒ 回落到旧口径（保留前 CompactProtectFirstN 条）。
func compactHeadStart(msgs []*Message, headTokens int) int {
	n := len(msgs)
	if n == 0 {
		return 0
	}
	if headTokens <= 0 {
		s := CompactProtectFirstN
		if s > n {
			s = n
		}
		return s
	}
	// ★ 首条也受预算约束：单条就超预算 ⇒ 它进中段（否则 13 万 token 的巨块永远压不动）。
	//   只有「放得进预算」的首条才是真正的任务陈述，才谈得上必留。
	if compactMessageTokens(*msgs[0]) > headTokens {
		return 0
	}
	start := 1 // 首条在预算内 ⇒ 必留
	acc := compactMessageTokens(*msgs[0])
	for start < CompactProtectFirstN && start < n {
		tok := compactMessageTokens(*msgs[start])
		if acc+tok > headTokens {
			break
		}
		acc += tok
		start++
	}
	return start
}

// CompactMessages — 计算压缩后的消息布局（返回: 摘要文本 + 需压缩的消息 id 集合）
// 规则（Hermes 借鉴）: 首 3 条 + 尾 20 条保留——中间生成摘要
func CompactMessages(msgs []Message) (summarySrc []Message, compressIDs []int64) {
	return CompactMessagesWithTail(msgs, 0)
}

// CompactMessagesWithTail —— 同上，但尾段按 token 预算保留（tailTokens<=0 ⇒ 回落条数口径）。
// 生产路径用 token 口径（CompactTailTokens）；旧调用方靠 tailTokens=0 保持原行为。
func CompactMessagesWithTail(msgs []Message, tailTokens int) (summarySrc []Message, compressIDs []int64) {
	n := len(msgs)
	// ★ token 口径下「条数少」不再等于「没得压」：21 条也可能有 19 万 token。
	// 只有回落条数口径（tailTokens<=0）时才用条数闸。
	if tailTokens <= 0 && n <= CompactProtectFirstN+CompactProtectLastN+1 {
		return nil, nil // 没得压
	}
	headTok := 0
	if tailTokens > 0 {
		headTok = tailTokens
		if headTok > 10_000 {
			headTok = 10_000
		}
	}
	start := CompactProtectFirstN
	if start > n {
		start = n
	}
	if headTok > 0 {
		if compactMessageTokens(msgs[0]) > headTok {
			start = 0 // 首条超预算 ⇒ 允许进中段（否则巨型首条永远压不动）
		} else {
			start = 1 // 首条在预算内 ⇒ 必留
			acc := compactMessageTokens(msgs[0])
			for start < CompactProtectFirstN && start < n {
				tok := compactMessageTokens(msgs[start])
				if acc+tok > headTok {
					break
				}
				acc += tok
				start++
			}
		}
	}
	end := n - CompactProtectLastN
	if tailTokens > 0 {
		total := 0
		for _, m := range msgs {
			total += compactMessageTokens(m)
		}
		if half := total / 2; half > 0 && tailTokens > half {
			tailTokens = half
		}
	}
	if tailTokens > 0 {
		acc := 0
		end = n
		for end > start+1 {
			tok := compactMessageTokens(msgs[end-1])
			if acc+tok > tailTokens {
				break
			}
			acc += tok
			end--
		}
		if end >= n {
			end = n - 1
		}
	}
	for i := start; i < end; i++ {
		summarySrc = append(summarySrc, msgs[i])
		compressIDs = append(compressIDs, msgs[i].ID)
	}
	return summarySrc, compressIDs
}

// splitForCompact 按条数切块；切点不落在 tool 上（tool 必须跟它前面的 assistant 同块）。
const compactChunkLimit = 40

// compactCallTimeout —— 单次压缩调用的上限。实测 40 条块 prompt 可达 24k，
// 蛋上跑一块超过 120 秒很常见；600 秒是「不赌它是快是慢」的余量。
const compactCallTimeout = 600 * time.Second

func splitForCompact(msgs []map[string]any, limit int) [][]map[string]any {
	if limit <= 0 || len(msgs) <= limit {
		return [][]map[string]any{msgs}
	}
	var out [][]map[string]any
	start := 0
	for start < len(msgs) {
		end := start + limit
		if end >= len(msgs) {
			end = len(msgs)
		} else {
			for end > start && fmt.Sprint(msgs[end]["role"]) == "tool" {
				end--
			}
			if end == start {
				end = start + limit
			}
		}
		out = append(out, msgs[start:end])
		start = end
	}
	return out
}

// head400 取字符串的前 400 个 rune（用于取证：避免 dump 件里塞入超长正文）。
func head400(s string) string {
	r := []rune(s)
	if len(r) > 400 {
		return string(r[:400])
	}
	return s
}
