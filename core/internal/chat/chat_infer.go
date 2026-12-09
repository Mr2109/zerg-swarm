// chat_infer.go — v2.5.7 对话推理（直接调网关 8082——轻量——不进 agent 子进程——Mr2109）
// 决策: 对话优先模型槽——对话活跃时任务排队（网关已有排队机制）
// C3: 流式支持（SSE——token 逐字——借鉴 Hermes/Codex）

package chat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/agent"
	"github.com/Mr2109/zerg-swarm/core/internal/infergeom"
	"github.com/Mr2109/zerg-swarm/core/internal/tracectx"
)

// ChatInfer — 对话推理器（网关客户端）
type ChatInfer struct {
	GatewayURL string // http://127.0.0.1:8082
	AuthToken  string // X-Auth-Token
	client     *http.Client

	// noWriteBeat — 连续无写盘轮数（按会话 ID 分桶，带锁）
	noWriteMu   sync.Mutex
	noWriteBeat map[string]int
}

// NewChatInfer — 创建推理器
func NewChatInfer(gatewayURL, authToken string) *ChatInfer {
	// T6.2（B11）：把我们**实际拨号**的对端登记到观测面 ⇒ 每条推理记录的 server.address/server.port
	// （Stable + sampling-relevant，多节点本地集群区分节点的标准位置）。只写一个变量，best-effort，
	// 不影响任何转发语义；网关**之后**的真实推理节点在本进程不可知 ⇒ 不猜（见 obs_semconv.go）。
	ObsSetInferEndpoint(gatewayURL)
	return &ChatInfer{
		GatewayURL:  gatewayURL,
		AuthToken:   authToken,
		noWriteBeat: make(map[string]int),
		// ⚠ 这里**不许**再写死 http.Client.Timeout：单轮时长的唯一真源是**按卵推导**
		//（loopcore 每轮用 chat.RoundTimeoutFor(model) 包 roundCtx；网关侧首 token 闸同表）。
		// 写死 120s 就是第二个、且更短的真相 ⇒ 思考型长轮必被它先掐死：
		// 实测 2026-09-17 23:56:42 `upstream_timeout: … Client.Timeout exceeded while awaiting headers`
		// total_ms=120006，而同一轮引擎真跑了 174s（子端 task 926：14150 token，23:54:42→23:57:36 正常完成）
		// ⇒ 掐死它的是这个 120s，不是闸（GATE 是 600s，roundCtx 是 1200s，都来不及生效）。
		client: &http.Client{},
	}
}

// roundCtxFor — 本轮请求的 ctx：调用方已带截止（loopcore 的 RoundTimeout）就**原样**用它；
// 没带才按卵推导补一个（≥ 首 token 闸）⇒ 任何情况下都不会出现"闸还没到就被掐"的自相矛盾，
// 也不会退化成无限期裸挂（RoundTimeoutFor 恒 ≥ 120s）。
func roundCtxFor(ctx context.Context, model string) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, RoundTimeoutFor(model))
}

// reasoningEffortChat — 对话推理的思考深度（Mr2109 定 low；**思考不能关**）。
//
// 这个常量是**两处同源**的关键：它既进发给 provider 的请求体（reasoning.effort），
// 又经 obs_semconv.go 落成 `gen_ai.request.reasoning.level`（规范：值 SHOULD 是发给 provider 的
// 原始字符串）⇒ 改这里就同时改了两边，观测面**永远**不会与请求体漂移。
const reasoningEffortChat = "low"

// InferResult — 推理结果（思考 + 正文分离——Hermes/Claude 式）
type InferResult struct {
	Content         string `json:"content"`
	Reasoning       string `json:"reasoning"`
	InputTokens     int    `json:"input_tokens"`
	OutputTokens    int    `json:"output_tokens"`
	ReasoningTokens int    `json:"reasoning_tokens"`
	// C4b 工具循环: 响应含 tool_calls 时填充（chat 格式 choices[].message.tool_calls）
	ToolCalls []agent.ToolCall `json:"tool_calls,omitempty"`
	// T1.4 批量几何：上游响应里抄下来的几何证据（nil = 上游不给/未取到 ⇒ 事件流里字段缺席，绝不编造）。
	// 消费方：internal/api 的轮次适配器 → chat.ObsTimer.SetGeometry → chat_obs.jsonl 的 geometry 块。
	Geometry *infergeom.Geometry `json:"geometry,omitempty"`
	// 收尾原因：上游 chat completions 的 choices[].finish_reason 原值（length/tool_calls/stop…）；
	// 本结构只承载原值（上游不给就留空），"空 ⇒ stop" 的兜底在消费侧（api/chat_handlers.go）。
	Finish string `json:"finish_reason,omitempty"`
	// BudgetBoosted —— 本轮曾因「思考吃光额度（finish=length 且正文空）」**加额重试过 1 次**。
	// 2026-12-09 Mr2109 拍：只重试一次、受 ctx 钳制；重试过就留痕，否则事后查不出慢/贵的原因。
	BudgetBoosted bool `json:"budget_boosted,omitempty"`
	// ── 「谁在应答」五格（缺口 GAP-20261019-01）────────────────────────────────
	// 来源 = 子端 `/infer` 的响应头 X-Zerg-Served-*（经网关透传；流式由 CopySSE 单独抄）。
	// 纪律与 Geometry 同：**缺席就留空，不编造**（取不到 = 如实缺席）。
	ServedModel  string `json:"served_model,omitempty"`
	ServedHost   string `json:"served_host,omitempty"`
	ServedPort   string `json:"served_port,omitempty"`
	ServedPid    string `json:"served_pid,omitempty"`
	ServedPinned string `json:"pinned,omitempty"`
	EmptyShells  bool
}

// servedIdentity 「谁在应答」五格的原样读数（全是字符串：端口/pid 也照上游原值抄，不解析、不猜）。
type servedIdentity struct {
	Model, Host, Port, Pid, Pinned string
}

// servedFromHeader 从响应头抄五格（任一格缺席 ⇒ 该格空串）。
func servedFromHeader(h http.Header) servedIdentity {
	return servedIdentity{
		Model:  h.Get("X-Zerg-Served-Model"),
		Host:   h.Get("X-Zerg-Served-Host"),
		Port:   h.Get("X-Zerg-Served-Port"),
		Pid:    h.Get("X-Zerg-Served-Pid"),
		Pinned: h.Get("X-Zerg-Served-Pinned"),
	}
}

// applyServed 把五格写进结果（nil 安全；逐格都写 —— 让上游缺席时结果里也是空）。
func (r *InferResult) applyServed(si servedIdentity) {
	if r == nil {
		return
	}
	r.ServedModel, r.ServedHost, r.ServedPort, r.ServedPid, r.ServedPinned =
		si.Model, si.Host, si.Port, si.Pid, si.Pinned
}

// sessionIDKey — 批次B(2026-09-10): 对话 session_id 经 ctx 透传给推理层
// 目的: 请求体带 session_id → 网关 LLMLingua 自动压缩 + 会话粘性 KV 前缀缓存对对话生效
type sessionIDKey struct{}

// WithSessionID — 注入会话 ID（chat_handlers 调用）
func WithSessionID(ctx context.Context, id string) context.Context {
	if id == "" {
		return ctx
	}
	return context.WithValue(ctx, sessionIDKey{}, id)
}

// SessionIDFromCtx — 读取会话 ID（chat_infer 组装 body 用）
func SessionIDFromCtx(ctx context.Context) string {
	v, _ := ctx.Value(sessionIDKey{}).(string)
	return v
}

// machineKey — ★ 2026-10-31：会话钉机经 ctx 透传到转发层（与 sessionIDKey 同形态，
// 不改 Infer 签名；ctx 是这条链上既有的传递面）。
type machineKey struct{}

// WithMachine — 注入「本会话钉哪台机」（空 = 不钉，行为与今天逐字一致）
func WithMachine(ctx context.Context, machine string) context.Context {
	if strings.TrimSpace(machine) == "" {
		return ctx
	}
	return context.WithValue(ctx, machineKey{}, strings.TrimSpace(machine))
}

// MachineFromCtx — 读取钉机（转发时写成 X-Zerg-Machine 头）
func MachineFromCtx(ctx context.Context) string {
	v, _ := ctx.Value(machineKey{}).(string)
	return v
}

// PinMissingHeaderName —— 「钉住的机器没有该模型时怎么办」这一枚一次性意图（只作用于本次请求）。
//
// 为什么另立一枚头而不是复用 env：clap 的 `--on-missing fallback|fail` 是**本轮**的显式意图
// （缺省 fail-closed），env 是**进程级**默认；两者同义时可叠加，但语义不能混（见 gateway/route_pin.go）。
const PinMissingHeaderName = "X-Zerg-Pin-Missing"

// pinMissingKey — 与 machineKey 同形态：ctx 透传，不改 Infer 签名。
type pinMissingKey struct{}

// WithPinMissing — 注入「本轮钉机缺模型时的处置」（只认 ""/"fail"/"fallback"；其它值原样透传给服务端再判）。
func WithPinMissing(ctx context.Context, mode string) context.Context {
	m := strings.ToLower(strings.TrimSpace(mode))
	if m == "" {
		return ctx
	}
	return context.WithValue(ctx, pinMissingKey{}, m)
}

// PinMissingFromCtx — 读取本轮处置（空 = 未声明 ⇒ 网关按缺省 fail-closed）。
func PinMissingFromCtx(ctx context.Context) string {
	v, _ := ctx.Value(pinMissingKey{}).(string)
	return v
}

// Infer — 单轮推理（历史 + 新用户消息 → 响应）
// msgs: 已有消息（role/content 顺序——含工具链）
// tools: 可选（chat 格式 tools 参数——C4b 工具循环用——缺省不带工具）
// 返回: 思考 + 正文（reasoning 分离——适配器铁律: 思考不能关——effort low 控深度）
// 2026-08-30 修正: 统一走 /v1/chat/completions——llama-server 流式 responses 对历史
// assistant 消息有 bug（output 空）——chat 格式字符串 content 历史完全兼容（实测）
// chatMaxOutputTokensDefault — 单轮输出上限**默认值**（2026-10-29：4096 → 8192 → **16384**）。
// ★ 16384 必须与 `gate.go` 的 `thinkingFloorSec` **成对**：16384 token @17.5t/s ≈ 936s，
//
//	单轮墙钟若还是 600s，长轮会在半路被掐（预算白抬）⇒ 思考型下限同步抬到 1200s。
//	两处任何一处单独改都会退回「预算装不下」或「墙钟装不下」。
//
// 为什么必须是 8192（实测 · 2026-10-29 会话 chat_20261029_004117_163ab0）：
//   - 那一发网关日志逐字 `predicted_n=4096`（== 本默认值）、`predicted_ms=234338`（17.47 token/s），
//     上游 `finish_reason=length`；DB 里落下的正文只有 **557 字符**，断在半个词上。
//   - 同一台卵的对照实测（2026-10-29 本单）：一条「写 800 字散文」的请求用掉 2672 token
//     （其中 **reasoning 1828** + 正文 844）⇒ 思考与正文**共用**这一个额度。
//     4096 里思考一占就是它的 2/3，留给正文的常常只有几百 token ⇒ 长答必被截。
//
// 时延代价（同一台卵 · 17.5 token/s）：上限吃满 ⇒ 4096 约 234s、8192 约 468s，
// 均 < GateSec/RoundTimeout 的思考型下限 600s（见 gate.go 的 thinkingFloorSec）⇒ 不会把
// 「截断」换成「单轮超时」。正常回答仍是模型自己 finish_reason=stop（不吃满就跑完）。
// 可用 ZERG_CHAT_MAX_TOKENS 覆盖（本机调参与离线实验用；负控就靠把它调到很小）。
const chatMaxOutputTokensDefault = 16384

// chatMaxOutputTokens 单轮输出上限（2026-10-25 定 · 只防跑飞）。
//
// 为什么要有：edge-node 实测解码 17.4 token/s（服务端 `eval time = 39,610 ms / 690 tokens`），
// 而 chat ask 出现过「要 25 行、把同一段重复吐 8 遍」的跑飞（atlas-t2v4 日志 4,622 B 里 7 个重复块）
// ⇒ 无上限时生成量可远超所需，撞 CLI 墙钟（420s）后整轮作废、零产物。
// 上限只截断**异常长尾**：正常回答仍是模型自己 finish_reason=stop。
// ★ 截断一旦发生，loopcore 侧会把它写进正文（truncation.go 的「已截断」标）—— 额度不是唯一的
// 可见性手段，两者必须成对：只有额度 ⇒ 截断还是隐形的。
func chatMaxOutputTokens() int {
	if v := strings.TrimSpace(os.Getenv("ZERG_CHAT_MAX_TOKENS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return chatMaxOutputTokensDefault
}

// ── 输出预算：思考 / 正文分账（GAP-20261029-12 · 2026-11-04）────────────────────
//
// 症状：思考型模型的 reasoning 与 content **共用同一个 max_tokens** ⇒ 思考一长正文就被截断；
// 反过来「为了保正文把思考压短」同样掉质量（本机卵的 --reasoning-budget 256 就是后者）。
//
// 真身（改前）：本文件 chatMaxOutputTokens() 对所有模型恒返回 16384，Infer / InferStream
// 两处同值 —— 与模型无关、与提示大小无关；网关 tokencap 只做 ctx 钳位，不认识「这段是思考、
// 那段是正文」⇒ 预算里没有任何一格叫「正文下限」。
//
// 实测（2026-11-04 · chat.db 最近 200 条 assistant · 用引擎 /tokenize 精算，不按字数猜）：
//
//	reasoning_tokens  P50=87   P90=1247 P99=6125 max=8552
//	content_tokens    P50=102  P90=804  P99=2537 max=6753
//	思考占全部输出 token 62.2%；7 条思考 > 4096（最长 8552）
//	⇒「思考吃预算」是可测的事实，不是感觉：中位轮次已有一多半输出花在思考上。
//
// 判据（三条，缺一不可）：
//  1. 思考上限**单独一个旋钮**：引擎侧 --reasoning-budget N 是硬截断（本机探针实测 N=256 ⇒
//     reasoning_tokens 恰好 256，随后正文照常出）。这里用 chatEngineThinkCapFor 镜像该值（事实）；
//     镜像不到（0）= 引擎没声明上界 ⇒ 按 thinkFactor 放大总预算，给正文留出空间。
//  2. 正文下限**先扣**：max_tokens 里先划掉思考上限，余下才是正文；正文可得 < 下限时
//     **先压思考、再压总量** —— ✗ 绝不允许「思考吃光 ⇒ 正文为空」。
//  3. 可观测：每次请求一行「思考上限 / 正文下限 / 正文可得 / max_tokens」，每次响应一行
//     「思考≈多少 token / 正文≈多少 token / finish」，越界当场告警。
//
// ★ 为什么不给模型写死 max_tokens：ctx 从 32k 到 262k 不等（本机 example-35b-v2 实跑 -c 262144），
// 写死任何数都会在某一档上要么浪费、要么饿死正文；这里只写**比例 + 下限 + 上限**。
const (
	// chatBodyFloorTokens — 正文下限（token）。实测 content P99=2537 ⇒ 留约 1.6 倍余量。
	chatBodyFloorTokens = 4096
	// chatThinkFactor — 引擎**没有**声明思考上界时的按卵放大系数（与 gateway/outbudget.go 的 1.5 同口径）。
	chatThinkFactor = 1.5
	// chatBudgetOutCeiling — 放大后的硬上限（与 gateway 的 maxOutCeiling 同值，防跑飞）。
	chatBudgetOutCeiling = 32768
	// chatTokensPerByte — 提示 token 估算口径（与 gateway.EstimatePromptTokens 同为 1 token ≈ 4 字节）。
	chatTokensPerByte = 4
	// chatBodyFloorHardMin — 硬下限：连这一格都装不下就**拒发**（与 max(ctx−prompt, 1024) 同口径）。
	// 4096 是**正常态**的正文预留；ctx 真紧时可降级到 1024~4096（日志点名），低于 1024 一律拒发。
	chatBodyFloorHardMin = 1024
	// noWriteBeatAfter — 连续无写盘轮数阈值：达到即在系统提示尾部追加硬指令（先落件再验证）。
	noWriteBeatAfter = 8
)

// chatBudgetPlan — 一轮输出的三格账（改前只有「max_tokens」一格，且各模型同值）。
//
// Ctx == 0 表示**未标定**：调用方不猜 ctx，也不据此拒发 —— 超窗由网关用真实 ctx fail-closed。
type chatBudgetPlan struct {
	Model     string
	Ctx       int    // 0 = 未标定
	CtxSrc    string // 环境 / 档案(事实) / 未标定
	PromptEst int    // 提示 token 估算（请求体字节 / 4）
	MaxTokens int    // 写进请求体的 max_tokens（思考 + 正文的总额）
	ThinkCap  int    // 本轮生效的思考上限
	CapSrc    string // 引擎(事实) / 计划(引擎未标定) / 无思考
	BodyFloor int    // 正文下限（本轮）
	BodyRoom  int    // 正文可得（= MaxTokens − ThinkCap）
	BodyWorst int    // 正文最坏可得（= MaxTokens − max(ThinkCap, 引擎思考上限)：引擎是硬截断，客户端改不了）
	Note      string // 人可读的异常/压制说明（空 = 无）
}

// chatThinkCapFor — 思考**计划**上界（token）：思考型 8192，非思考型 0。
// 为什么 8192：实测 reasoning P99=6125 / max=8552 ⇒ 覆盖 99%+，又不超过总额度的一半
// （正文仍可得 8192 ≥ 下限 4096）。这是「希望给思考多少」，事实以引擎旋钮为准。
func chatThinkCapFor(model string) int {
	m := strings.ToLower(model)
	for _, k := range []string{"qwen3", "deepseek", "nemotron", "example-35b-v2"} {
		if strings.Contains(m, k) {
			return 8192
		}
	}
	return 0
}

// chatEngineThinkCapFor — 引擎侧 --reasoning-budget 的镜像（事实；0 = 未声明/未标定）。
//
// 真源在 agent/internal/modeladapter/{example-35b-v2,qwen38flash,k2horizon}.go 的 BuildArgs —— 三族均为 4096；
// 2026-11-05 edge-node 在跑引擎 argv 实证：`--reasoning-budget 4096`（zerg agent engines edge-node）。
// 实测该旋钮是**硬截断**：--reasoning-budget 4096 ⇒ reasoning_tokens ≤ 4096。
// ⚠ core 与 agent 两个包不能互相 import ⇒ 这里镜像；镜像漂移由「思考越界」告警兜底
// （实际 reasoning > 本值 ⇒ 日志点名 engine_cap_not_applied），并由
// chat_budget_split_test.go 的 TestChatEngineThinkCapMirrorMatchesAdapters 直接读适配器源码对表。
// ★ 漂移的代价（本文件曾写 256，适配器早已是 4096）：账上「正文可得」= max−256，引擎却能吃 4096
// ⇒ 紧 ctx 下正文实际比账面少 3840 token，正是 GAP-20261029-12 的形状（思考吃预算、正文被截）。
func chatEngineThinkCapFor(model string) int {
	// ★ 2026-11-24 治本：**先读部署事实**，常量镜像只当兜底。
	//   实测落差：Mr2109 上 example-35b-v2 引擎 `--reasoning-budget 16384`，镜像曾是 4096
	//   ⇒ 正文额度多算 12288 token ⇒ 思考吃光正文、finish=length、0 落件。
	if v := strings.TrimSpace(os.Getenv("ZERG_ENGINE_THINK_CAP")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	ensureEngineThinkCapsLoaded()
	if n, ok := LookupEngineThinkCap(model); ok {
		return n
	}
	// ★ Mr2109 2026-11-24 定（统一口径）：**思考上限 = 该模型最大上下文的 10%**。
	//   依据：主流四家（Anthropic budget_tokens < max_tokens；Qwen3 官方示例思考占输出 50%；
	//   Gemini 硬截断到上限即返回截断/空输出；llama.cpp --reasoning-budget 是硬截断采样器）
	//   没有任何一家给"整窗"——给整窗等于数学上保证正文为空。
	//   10% 对 262144 窗口 = 26214，是实测 P99(6111) 的 4.3 倍、max(8552) 的 3 倍 ⇒ 宽裕且留足正文。
	// ★ 但**非思考型**模型不给思考额度（gemma 这类没有 reasoning 通道，给了等于白扣正文）：
	//   先看族别，思考族才按 10% 给。
	// 「是不是思考型」= 计划档认它 **或** 适配器给它声明过上限（如 k2：镜像有、计划表没有）。
	if chatThinkCapFor(model) > 0 || chatEngineThinkCapMirror(model) > 0 {
		if ctx, _ := chatCtxWindowFor(model); ctx > 0 {
			return ctx / 10
		}
	}
	return chatEngineThinkCapMirror(model)
}

// chatEngineThinkCapMirror — 适配器声明的引擎思考上限（**兜底常量**，只在 ctx 未知时用）。
func chatEngineThinkCapMirror(model string) int {
	m := strings.ToLower(model)
	for _, k := range []string{"example-35b-v2", "qwen3.8", "k2"} {
		if strings.Contains(m, k) {
			return 4096
		}
	}
	return 0
}

// chatCtxWindowFromAdapters — 镜像 adapter.ContextWindow() 的第三档（事实；0 = 无匹配，不猜）。
//
// 真源在 agent/internal/modeladapter/*.go 的 ContextWindow()（core 与 agent 两 module 不能 import）：
//   - example-35b-v2 / qwen3 / qwen3.8-flash → 262144
//   - example-moe-36b → 32768（node-a 内存受限，显式 -c 32768；原生 512K）
//   - ds4(deepseek) → 524288
//   - gemma → 131072
//
// generic 的 Name() 为空（兜底族，非前缀匹配）⇒ 不纳入镜像表。
// 前缀匹配，最长前缀优先（与 Dispatch 同口径）。漂移由
// chat_ctx_mirror_test.go 的 TestChatCtxWindowMirrorMatchesAdapters 直接读适配器源码对表。
func chatCtxWindowFromAdapters(model string) (int, string) {
	if model == "" {
		return 0, ""
	}
	m := strings.ToLower(model)
	type entry struct {
		name string
		ctx  int
	}
	table := []entry{
		{"qwen3.8-flash", 262144},
		{"qwen3", 262144},
		{"example-35b-v2", 262144},
		{"example-moe-36b", 32768},
		{"deepseek", 524288},
		{"gemma", 131072},
	}
	best, bestLen, bestCtx := "", 0, 0
	for _, e := range table {
		if strings.HasPrefix(m, e.name) && len(e.name) > bestLen {
			best, bestLen, bestCtx = e.name, len(e.name), e.ctx
		}
	}
	if best == "" {
		return 0, ""
	}
	if bestCtx > 0 {
		return bestCtx, "适配器"
	}
	return 0, ""
}

// chatCtxWindowFor — 本模型的 ctx（0 = 未标定，**不猜**）。优先级：环境 > 档案(事实) > 适配器。
// 档案字段 ctx_window 与 gateway 的取值口径同源（配置只算意图，档案才是事实）。
func chatCtxWindowFor(model string) (int, string) {
	if v := strings.TrimSpace(os.Getenv("ZERG_CHAT_CTX_TOKENS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n, "环境"
		}
	}
	if dir := eggProfileDir(); dir != "" && model != "" {
		if b, err := os.ReadFile(filepath.Join(dir, model+".yaml")); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				line = strings.TrimSpace(line)
				if !strings.HasPrefix(line, "ctx_window:") {
					continue
				}
				if n, perr := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "ctx_window:"))); perr == nil && n > 0 {
					return n, "档案(事实)"
				}
			}
		}
	}
	// 第三档：注册表（部署事实）——main 启动时从 fleet.yaml 构建的 compactModelCtxs。
	// 部署时引擎可能用 -c 8192 跑，模型原生上限不是真相 ⇒ 注册表优先于适配器。
	if ctx := compactModelCtxs[model]; ctx > 0 {
		return ctx, "注册表"
	}
	// 第四档：适配器镜像表（模型原生上限；仅在既无档案又无部署登记时兜底）。
	// 前缀匹配、最长前缀优先（与 Dispatch 同口径）。漂移由 chat_ctx_mirror_test.go 的
	// TestChatCtxWindowMirrorMatchesAdapters 直接读适配器源码对表，漂移即 FAIL。
	if ctx, src := chatCtxWindowFromAdapters(model); ctx > 0 {
		return ctx, src
	}
	return 0, "未标定"
}

// chatBudgetReserve — 安全余量（与 gateway/outbudget.go 同一公式：ctx×10%，下限 2048）。
func chatBudgetReserve(ctx int) int {
	if r := ctx / 10; r > 2048 {
		return r
	}
	return 2048
}

// ctxKeyBudgetBoost —— 「本轮是加额重试」的载体（值 = 倍数，正常 1）。
type ctxKeyBudgetBoost struct{}

// ctxBudgetBoost —— 读倍数；未设 ⇒ 1（**零值语义，绝不影响正常请求**）。
func ctxBudgetBoost(ctx context.Context) int {
	if v, ok := ctx.Value(ctxKeyBudgetBoost{}).(int); ok && v > 1 {
		return v
	}
	return 1
}

// withBudgetBoost —— 派生一个「加额」ctx（只用于重试那一发）。
func withBudgetBoost(ctx context.Context, mult int) context.Context {
	return context.WithValue(ctx, ctxKeyBudgetBoost{}, mult)
}

// chatBudgetFor — 算出本轮的「思考上限 / 正文下限 / max_tokens」。
//
// 规则（顺序即优先级）：
//  1. 总额度 base = chatMaxOutputTokens()（默认 16384；ZERG_CHAT_MAX_TOKENS 可覆盖），
//     ctx 已知时再按 avail = ctx − prompt − reserve 收窄；
//  2. 思考上限：引擎声明了（镜像命中）⇒ 用引擎值；没声明 ⇒ 用计划档，并把总额度按
//     thinkFactor 放大（思考与正文仍共用一份预算时，放大才不会让思考挤掉正文）；
//  3. 正文下限：先扣思考，余下即正文可得；不足 chatBodyFloorTokens ⇒ 压思考上限；
//     连下限都装不下（avail ≤ 0）⇒ 返回错误，由调用方**拒发**（fail-closed）。
func chatBudgetFor(model string, promptBytes int) (chatBudgetPlan, error) {
	p := chatBudgetPlan{Model: model, BodyFloor: chatBodyFloorTokens}
	if promptBytes > 0 {
		p.PromptEst = promptBytes / chatTokensPerByte
	}
	base := chatMaxOutputTokens()
	p.MaxTokens = base

	ctx, src := chatCtxWindowFor(model)
	p.Ctx, p.CtxSrc = ctx, src
	avail := 0
	if ctx > 0 {
		reserve := chatBudgetReserve(ctx)
		avail = ctx - p.PromptEst - reserve
		if avail < chatBodyFloorHardMin {
			return p, fmt.Errorf("chat: 输出预算不足（ctx=%d 来源=%s prompt≈%d 安全余量=%d ⇒ 只剩 %d token，低于正文硬下限 %d）——本轮拒发，不静默截断",
				ctx, src, p.PromptEst, reserve, avail, chatBodyFloorHardMin)
		}
		// ★ Mr2109 2026-11-11：有 ctx 就按可用窗口给足 —— 写死常数上限会把思考型模型的正文挤掉
		//   （实测 example-35b-v2 在 4096/32768 档下连续三次「思考吃光额度、零落件」）。
		p.MaxTokens = avail
	}

	thinkPlan := chatThinkCapFor(model)
	engineCap := chatEngineThinkCapFor(model)
	switch {
	case engineCap > 0:
		p.ThinkCap, p.CapSrc = engineCap, "引擎(事实)"
		if thinkPlan > engineCap {
			p.Note = fmt.Sprintf("引擎思考上限 %d < 计划档 %d ⇒ 思考被压短（放开要靠 --reasoning-budget）", engineCap, thinkPlan)
		}
	case thinkPlan > 0:
		p.ThinkCap, p.CapSrc = thinkPlan, "计划(引擎未标定)"
		// 引擎没有独立上界 ⇒ 思考与正文仍共用总额度 ⇒ 按卵放大，正文才不会被思考挤掉。
		enlarged := int(float64(p.MaxTokens) * chatThinkFactor)
		if enlarged > chatBudgetOutCeiling {
			enlarged = chatBudgetOutCeiling
		}
		if ctx > 0 && enlarged > avail {
			enlarged = avail
		}
		p.MaxTokens = enlarged
		p.Note = "引擎未声明思考上界 ⇒ 按 thinkFactor 放大总额度"
	default:
		p.ThinkCap, p.CapSrc = 0, "无思考"
	}

	if p.BodyFloor > p.MaxTokens {
		p.BodyFloor = p.MaxTokens
		p.Note = joinNote(p.Note, fmt.Sprintf("正文下限降级到 %d（上下文紧）", p.BodyFloor))
	}
	if p.MaxTokens-p.ThinkCap < p.BodyFloor {
		p.ThinkCap = p.MaxTokens - p.BodyFloor
		if p.ThinkCap < 0 {
			p.ThinkCap = 0
		}
		p.Note = joinNote(p.Note, fmt.Sprintf("思考上限被正文下限压到 %d", p.ThinkCap))
	}
	p.BodyRoom = p.MaxTokens - p.ThinkCap
	p.BodyWorst = p.BodyRoom
	if engineCap > p.ThinkCap {
		p.BodyWorst = p.MaxTokens - engineCap
		if p.BodyWorst < 0 {
			p.BodyWorst = 0
		}
	}
	// 引擎侧思考上限是硬截断，客户端「压思考」只改账面、改不了引擎 ⇒ 正文可能仍拿不到下限，
	// 必须如实点名（否则账面 4096、实际 624，就是 GAP-20261029-12 那种「正文莫名被断」）。
	if engineCap > p.ThinkCap && p.BodyWorst < p.BodyFloor {
		p.Note = joinNote(p.Note, fmt.Sprintf("引擎思考上限 %d 客户端改不了 ⇒ 正文最坏只剩 %d（账面按思考 %d 记）", engineCap, p.BodyWorst, p.ThinkCap))
	}
	return p, nil
}

// joinNote — 拼观测附注（空串不产生分隔符）。
func joinNote(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + " · " + b
}

// String — 预算的人可读一格式（日志与单测共用同一份，✗ 各拼一份）。
func (p chatBudgetPlan) String() string {
	ctxText := "未标定"
	if p.Ctx > 0 {
		ctxText = fmt.Sprintf("%d(%s)", p.Ctx, p.CtxSrc)
	}
	note := ""
	if p.Note != "" {
		note = " · " + p.Note
	}
	return fmt.Sprintf("model=%s ctx=%s prompt≈%d max_tokens=%d 思考上限=%d(%s) 正文下限=%d 正文可得=%d 正文最坏=%d%s",
		p.Model, ctxText, p.PromptEst, p.MaxTokens, p.ThinkCap, p.CapSrc, p.BodyFloor, p.BodyRoom, p.BodyWorst, note)
}

// logf — 请求面观测：一行看清「思考给了多少 / 正文保了多少 / 总额多少」。
func (p chatBudgetPlan) logf() { log.Printf("[chat] 输出预算 %s", p.String()) }

// logResult — 响应面观测：思考实际用了多少、正文剩多少；越界/空正文当场点名。
func (p chatBudgetPlan) logResult(res *InferResult) {
	if res == nil {
		return
	}
	rt := res.ReasoningTokens
	if rt == 0 && res.Reasoning != "" {
		rt = len([]rune(res.Reasoning)) / 4
	}
	ct := (len([]rune(res.Content)) + 1) / 2 // 向上取整：非空正文不许显示成 0
	warn := ""
	// 越界判据以**引擎事实**为准（计划档被正文下限压短后不再是引擎的上界）。
	eff := p.ThinkCap
	if cp := chatEngineThinkCapFor(p.Model); cp > eff {
		eff = cp
	}
	if eff > 0 && rt > eff*11/10 {
		warn += " ⚠思考越界(engine_cap_not_applied)"
	}
	if strings.TrimSpace(res.Content) == "" && res.Finish == "length" {
		warn += " ⚠正文空·预算被思考吃光"
	}
	log.Printf("[chat] 输出用量 model=%s 思考≈%dtok 正文≈%dtok finish=%s 预算=max_tokens %d(思考%d+正文可得%d)%s",
		p.Model, rt, ct, res.Finish, p.MaxTokens, p.ThinkCap, p.BodyRoom, warn)
}

func (c *ChatInfer) Infer(ctx context.Context, model string, sysPrompt string, msgs []map[string]any,
	tools ...[]map[string]any) (*InferResult, error) {
	// 先落件再验证硬节拍：按本轮工具面更新连续无写盘计数，达阈值则注入硬指令。
	sysPrompt = c.applyNoWriteBeat(ctx, sysPrompt, tools...)
	// 组装 messages：system + 历史消息（chat 格式——字符串 content）
	msgsAll := make([]map[string]any, 0, len(msgs)+1)
	msgsAll = append(msgsAll, map[string]any{"role": "system", "content": sysPrompt})
	msgsAll = append(msgsAll, msgs...)

	body := map[string]any{
		"model":     model,
		"messages":  msgsAll,
		"stream":    false,                                         // C3 流式走 InferStream——这里保持非流式（C2 兼容）
		"reasoning": map[string]any{"effort": reasoningEffortChat}, // 思考不能关——low 控深度（Mr2109）
	}
	// 输出预算（思考/正文分账）不在这里写：要等 tools 拼完、按**整个请求体**估提示后再写
	// —— GAP-20261029-12，见 chatBudgetFor。
	// 批次B(2026-09-10): 带 session_id → 网关 LLMLingua 压缩 + 粘性前缀缓存对对话生效
	if sid := SessionIDFromCtx(ctx); sid != "" {
		body["session_id"] = sid
	}
	// T-03（2026-11-05）：ZERG_SEED 设了 ⇒ 请求体带 seed（评测/复跑要逐字可比）；未设 ⇒ 一个字节不动。
	// 放在预算估算之前 —— seed 也是请求体的一部分，估提示面时不许漏。
	agent.ApplySeed(body)
	// GAP-20261017-14：本轮工具面（恰好一个工具时才有非 nil face ⇒ 裸参数对象可判归属）
	var face *toolFace
	var realTools []map[string]any
	if len(tools) > 0 && len(tools[0]) > 0 {
		// P4-50 修复: __temp__ 是温度标记（收尾轮 0.3）——不是真 tools——必须剥离（node-a 拒绝 Missing tool type）
		realTools = make([]map[string]any, 0, len(tools[0]))
		for _, t := range tools[0] {
			if _, isTemp := t["__temp__"]; isTemp {
				continue
			}
			realTools = append(realTools, t)
		}
		face = soleToolFace(realTools)
		if len(realTools) > 0 {
			body["tools"] = realTools
		}
	}
	// GAP-20261017-15：请求里**没带** tools ⇒ 本轮真实工具面是「提示面工具」（见 promptSoleFace）。
	// 「带了一个只含 __temp__ 的标记」= 调用方**显式**声明本轮没有工具面（收尾轮）⇒ 不兜底。
	if len(tools) == 0 || len(tools[0]) == 0 {
		face = promptSoleFace()
	}
	// 输出预算（GAP-20261029-12）：先按「不含 max_tokens」的完整请求体估提示，再写回分档后的总额。
	// 剩余空间装不下 ⇒ 这里直接报错（fail-closed：✗ 不静默截断、✗ 不退回写死值）。
	probe, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("chat: 序列化失败: %w", err)
	}
	plan, berr := chatBudgetFor(model, len(probe))
	if berr != nil {
		return nil, berr
	}
	body["max_tokens"] = plan.MaxTokens * ctxBudgetBoost(ctx)
	// ★ 2026-12-09：加额重试的放大值也要受**同一套上限**钳制（宁可放弃重试，不许超窗）。
	if b := ctxBudgetBoost(ctx); b > 1 {
		mt := body["max_tokens"].(int)
		if plan.Ctx > 0 {
			if lim := plan.Ctx - plan.PromptEst - chatBudgetReserve(plan.Ctx); mt > lim && lim > 0 {
				mt = lim
			}
		}
		if mt > chatBudgetOutCeiling {
			mt = chatBudgetOutCeiling
		}
		body["max_tokens"] = mt
	}
	plan.logf()
	data, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("chat: 序列化失败: %w", err)
	}

	reqCtx, cancel := roundCtxFor(ctx, model)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, "POST", c.GatewayURL+"/v1/chat/completions", bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("chat: 构造请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	// ★ 2026-10-31：会话钉机 —— 网关按 X-Zerg-Machine 头把本次请求钉到指定子端（route_pin.go
	//   的「请求头」那一档：零落盘、只作用于本次请求）。空 ⇒ 不发头，行为与今天逐字一致。
	if m := MachineFromCtx(ctx); m != "" {
		req.Header.Set("X-Zerg-Machine", m)
		// ★ `--on-missing fallback`（本轮显式意图）：只随钉机请求发这一枚；空 ⇒ 不发头，
		//   网关按缺省 fail-closed（"钉住即钉住" 的旧行为逐字不变）。
		if pm := PinMissingFromCtx(ctx); pm != "" {
			req.Header.Set(PinMissingHeaderName, pm)
		}
	}
	if c.AuthToken != "" {
		req.Header.Set("X-Auth-Token", c.AuthToken)
	}
	// T1.6 传播：对话客户端 → 网关 也是这条链上的一跳（会话取 ctx 里注入的 session_id）。
	// 带上后：网关入站会**沿用**同一条 trace，再转发给子端时仍是同一条 ⇒ 一条链从轮次事件贯穿到子端。
	tracectx.Propagate(req.Header, nil, SessionIDFromCtx(ctx), tracectx.ReplayMarked())

	resp, err := c.client.Do(req)
	if err != nil {
		// OBS-2：区分「上游超时」与「客户端取消」——两者处置不同（可重试 vs 不重试）
		if errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err) {
			return nil, &ChatInferError{Code: ChatErrUpstreamTimeout, Err: err}
		}
		if ctx.Err() != nil {
			return nil, &ChatInferError{Code: ChatErrClientAborted, Err: err}
		}
		return nil, fmt.Errorf("chat: 调网关失败: %w", err)
	}
	defer resp.Body.Close()
	served := servedFromHeader(resp.Header) // ★ GAP-20261019-01：谁在应答（响应头）

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("chat: 网关返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("chat: 读响应失败: %w", err)
	}
	if os.Getenv("ZERG_DEBUG") != "" {
		fmt.Printf("[chat:infer] status=%d raw_len=%d raw_head=%s\n", resp.StatusCode, len(raw), truncateArgs(string(raw), 200))
	}
	res, perr := parseChatResult(raw, face)
	res.applyServed(served)
	plan.logResult(res)
	// T1.4 批量几何：非流式响应体里同样抄一份（拿不到 ⇒ 不设 ⇒ 事件流里字段缺席，绝不编造）。
	// ⚠ 响应被截断（node-a 截断容错路径）时 JSON 不完整 ⇒ 解析不出几何 ⇒ 缺席（宁缺不编）。
	if res != nil {
		if g, _ := infergeom.Parse(raw); g.Any() {
			res.Geometry = &g
		}
	}
	// P0-7 记忆出站剥离(非流式):正文剥掉成对 <memory-context>…</memory-context> 标签
	if res != nil {
		res.Content = StripMemoryContextBlock(res.Content)
	}
	// ★ 2026-12-09：非流式同样只重试一次（与 InferStream 同一判据、同一上限）
	if perr == nil && res != nil && res.Finish == "length" && strings.TrimSpace(res.Content) == "" && ctxBudgetBoost(ctx) < 2 {
		if r2, e2 := c.Infer(withBudgetBoost(ctx, 2), model, sysPrompt, msgs, tools...); e2 == nil && r2 != nil {
			if strings.TrimSpace(r2.Content) != "" || r2.Finish != "length" {
				r2.BudgetBoosted = true
				return r2, nil
			}
		}
	}
	return res, perr
}

// InferStream — 流式推理（SSE——reasoning/content 逐段回调）
// onDelta: 回调（type: reasoning/output + text）——nil 回调 = 丢弃
// tools: 可选（chat 格式 tools 参数——D2 流式工具循环——缺省不带）
// 返回: 完整结果（流结束后——含 ToolCalls——新版 llama-server 流式推 tool_calls 完整 JSON）
// 2026-08-30 修正: 走 /v1/chat/completions 流式——llama-server responses 流式对历史
// assistant 消息有 bug（output 空——实测）——chat 格式流式历史兼容 + reasoning_content 思考分离
func (c *ChatInfer) InferStream(ctx context.Context, model string, sysPrompt string, msgs []map[string]any,
	onDelta func(deltaType, text string), tools ...[]map[string]any) (*InferResult, error) {
	// 先落件再验证硬节拍：按本轮工具面更新连续无写盘计数，达阈值则注入硬指令。
	sysPrompt = c.applyNoWriteBeat(ctx, sysPrompt, tools...)
	// P4-47 Hermes 规范: 温度 0.0（采样方差破坏 tool_call 内 JSON——fast.io 官方: Any sampling variance above zero can corrupt the JSON structure inside tool_call tags）
	// P4-48 收尾轮温度: tools 里带 "__temp__" 特殊项 → 覆盖（收尾轮 0.3——最终回答多样性——工具轮恒 0.0）
	toolTemp := 0.0
	if len(tools) > 0 {
		for _, t := range tools[0] {
			if v, ok := t["__temp__"].(float64); ok {
				toolTemp = v
			}
		}
	}
	msgsAll := make([]map[string]any, 0, len(msgs)+1)
	msgsAll = append(msgsAll, map[string]any{"role": "system", "content": sysPrompt})
	msgsAll = append(msgsAll, msgs...)

	body := map[string]any{
		"model":     model,
		"messages":  msgsAll,
		"stream":    true,
		"reasoning": map[string]any{"effort": reasoningEffortChat},
		// ★ 2026-11-23（GAP-20261110-03）：流式也必须带 usage。
		//   llama-server（OpenAI 兼容）默认**不**在流里发 usage —— 必须显式请求：
		//   stream_options.include_usage=true ⇒ 末尾多一枚独立 chunk（choices 为空、带 usage）。
		//   下面的流解析（本件 820/1056 行）本来就在等这枚 chunk，缺的只是这一句请求。
		//   ✗ 不加它 ⇒ 压缩触发只能靠本地估算，与引擎真实 token 数长期对不上。
		"stream_options": map[string]any{"include_usage": true},
	}
	// 输出预算（思考/正文分账）等 tools 拼完后按整个请求体算 —— 同 Infer，见 chatBudgetFor。
	// 批次B(2026-09-10): 带 session_id（同 Infer——粘性缓存/LLMLingua 对对话生效）
	if sid := SessionIDFromCtx(ctx); sid != "" {
		body["session_id"] = sid
	}
	agent.ApplySeed(body) // T-03：同 Infer（流式口同一个旋钮）
	body["temperature"] = toolTemp
	// GAP-20261017-14：本轮工具面（恰好一个工具时才有非 nil face ⇒ 裸参数对象可判归属）
	var face *toolFace
	var realTools []map[string]any
	if len(tools) > 0 && len(tools[0]) > 0 {
		// P4-50 修复: __temp__ 是温度标记（收尾轮 0.3）——不是真 tools——必须剥离（node-a 拒绝 Missing tool type）
		realTools = make([]map[string]any, 0, len(tools[0]))
		for _, t := range tools[0] {
			if _, isTemp := t["__temp__"]; isTemp {
				continue
			}
			realTools = append(realTools, t)
		}
		face = soleToolFace(realTools)
		if len(realTools) > 0 {
			body["tools"] = realTools
		}
	}
	// GAP-20261017-15：请求里**没带** tools ⇒ 本轮真实工具面是「提示面工具」（见 promptSoleFace）。
	// 「带了一个只含 __temp__ 的标记」= 调用方**显式**声明本轮没有工具面（收尾轮）⇒ 不兜底。
	if len(tools) == 0 || len(tools[0]) == 0 {
		face = promptSoleFace()
	}
	// 输出预算（GAP-20261029-12）：同 Infer —— 按完整请求体估提示，再写回分档后的总额。
	probe, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("chat: 序列化失败: %w", err)
	}
	plan, berr := chatBudgetFor(model, len(probe))
	if berr != nil {
		return nil, berr
	}
	body["max_tokens"] = plan.MaxTokens * ctxBudgetBoost(ctx)
	// ★ 2026-12-09：加额重试的放大值也要受**同一套上限**钳制（宁可放弃重试，不许超窗）。
	if b := ctxBudgetBoost(ctx); b > 1 {
		mt := body["max_tokens"].(int)
		if plan.Ctx > 0 {
			if lim := plan.Ctx - plan.PromptEst - chatBudgetReserve(plan.Ctx); mt > lim && lim > 0 {
				mt = lim
			}
		}
		if mt > chatBudgetOutCeiling {
			mt = chatBudgetOutCeiling
		}
		body["max_tokens"] = mt
	}
	plan.logf()
	data, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("chat: 序列化失败: %w", err)
	}
	dumpPrompt(data) // 诊断：ZERG_DUMP_PROMPT 存在时转储实际请求体（默认关）

	reqCtx, cancel := roundCtxFor(ctx, model)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, "POST", c.GatewayURL+"/v1/chat/completions", bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("chat: 构造请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	// ★ 2026-10-31：会话钉机 —— 网关按 X-Zerg-Machine 头把本次请求钉到指定子端（route_pin.go
	//   的「请求头」那一档：零落盘、只作用于本次请求）。空 ⇒ 不发头，行为与今天逐字一致。
	if m := MachineFromCtx(ctx); m != "" {
		req.Header.Set("X-Zerg-Machine", m)
		// ★ `--on-missing fallback`（本轮显式意图）：只随钉机请求发这一枚；空 ⇒ 不发头，
		//   网关按缺省 fail-closed（"钉住即钉住" 的旧行为逐字不变）。
		if pm := PinMissingFromCtx(ctx); pm != "" {
			req.Header.Set(PinMissingHeaderName, pm)
		}
	}
	if c.AuthToken != "" {
		req.Header.Set("X-Auth-Token", c.AuthToken)
	}
	// T1.6 传播：对话客户端 → 网关 也是这条链上的一跳（会话取 ctx 里注入的 session_id）。
	// 带上后：网关入站会**沿用**同一条 trace，再转发给子端时仍是同一条 ⇒ 一条链从轮次事件贯穿到子端。
	tracectx.Propagate(req.Header, nil, SessionIDFromCtx(ctx), tracectx.ReplayMarked())

	resp, err := c.client.Do(req)
	if err != nil {
		// OBS-2：区分「上游超时」与「客户端取消」——两者处置不同（可重试 vs 不重试）
		if errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err) {
			return nil, &ChatInferError{Code: ChatErrUpstreamTimeout, Err: err}
		}
		if ctx.Err() != nil {
			return nil, &ChatInferError{Code: ChatErrClientAborted, Err: err}
		}
		return nil, fmt.Errorf("chat: 调网关失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("chat: 网关返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}

	// 解析 chat SSE 流（data: {...delta...}——D2 流式 tool_calls 完整 JSON）
	res := &InferResult{}
	// ★ GAP-20261019-01：流式的「谁在应答」在**响应头**里（网关 CopySSE 已单独抄这五格）；
	//   同时它也会出现在 api 层的 `done` 帧（给只读 SSE 的客户端）。
	res.applyServed(servedFromHeader(resp.Header))
	// T1.4 批量几何：llama.cpp 把 timings/usage/system_fingerprint 放在**末块**（实测），
	// 这里只留**最后一条**"像几何"的块，流结束后统一解析（不逐块解析：省成本 + 只认最终几何）。
	var geomTail []byte
	// ★ 流式 tool_calls 的**累积器**（按 index 合并，收尾滤空壳）——见下方 D2 段注释。
	var toolAcc []agent.ToolCall
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payload := strings.TrimPrefix(line, "data: ")
		if payload == "[DONE]" {
			break
		}
		// 先抄几何尾窗，再解析 delta——不依赖 choices 形态（末块 choices 可能为空/无 delta）
		if infergeom.CarriesGeometry([]byte(payload)) {
			geomTail = []byte(payload)
		}
		var ev struct {
			Choices []struct {
				Delta struct {
					Role             string         `json:"role"`
					Content          string         `json:"content"`
					ReasoningContent string         `json:"reasoning_content"`
					ToolCalls        []chatToolCall `json:"tool_calls"`
				} `json:"delta"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
			Usage struct {
				PromptTokens     int `json:"prompt_tokens"`
				CompletionTokens int `json:"completion_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal([]byte(payload), &ev); err != nil {
			continue
		}
		// ★ 2026-11-23（GAP-20261110-03 第二刀）：usage 只在**末尾独立 chunk**（choices 为空）里来，
		//   必须在 `len(choices)==0 ⇒ continue` **之前**收下 —— 原来那行 continue 把它整块吞掉
		//   （实测：请求已带 include_usage、引擎也回了 usage 行，但 output_tokens 恒 0）。
		if ev.Usage.PromptTokens > 0 {
			res.InputTokens = ev.Usage.PromptTokens
		}
		if ev.Usage.CompletionTokens > 0 {
			res.OutputTokens = ev.Usage.CompletionTokens
		}
		if len(ev.Choices) == 0 {
			continue
		}
		d := ev.Choices[0].Delta
		// 收尾原因原值捕获（末块才带 finish_reason；空块不覆盖 ⇒ 留最后一次非空值）
		if ev.Choices[0].FinishReason != "" {
			res.Finish = ev.Choices[0].FinishReason
		}
		if d.ReasoningContent != "" {
			res.Reasoning += d.ReasoningContent
			res.ReasoningTokens += len([]rune(d.ReasoningContent)) / 4
			if onDelta != nil {
				onDelta("reasoning", d.ReasoningContent)
			}
		}
		if d.Content != "" {
			res.Content += d.Content
			if onDelta != nil {
				// P4-45 XML 工具调用不推正文（example-35b-v2 训练格式——content 流式是 XML 标签）
				if !strings.Contains(res.Content, "<tool_call>") {
					onDelta("output", d.Content)
				}
			}
		}
		// D2 流式 tool_calls（新版 llama-server 完整 JSON——非增量）
		// ★ 2026-11-08：流里可能夹**空壳增量**（id/name/arguments 全空的占位，实测一轮 16 条）。
		// 旧写法每片都 append ⇒ 库里落一串空调用：既执行不了、也不告警，还会污染后续历史装配。
		// 现在按 `index` 合并（同 index 只保留一份、后到的非空字段覆盖），收尾再滤掉没有名字的。
		for _, tc := range d.ToolCalls {
			toolAcc = mergeToolCallDelta(toolAcc, tc, parseToolArgs)
		}
	}
	// 收尾：只保留**有名字**的调用（空壳增量是流式占位，不是真调用）；空 id 补一个稳定值。
	res.ToolCalls = finishToolCalls(toolAcc)
	// 空壳判定：发了 0 片空调（空壳增量）但一条有名字都没有 ⇒ 本轮空转，loopcore 据此补一次提示。
	// 实际：len(toolAcc) > 0 且 len(res.ToolCalls) == 0
	res.EmptyShells = len(toolAcc) > 0 && len(res.ToolCalls) == 0
	// P4-45 适配器原则（Mr2109: 不同模型不同标准——适配器负责转换）
	// example-35b-v2 训练格式 = XML 工具调用（模板要求 <tool_call><function=X><parameter=K>V</parameter></function></tool_call>）
	// 模型输出 XML（正确行为）——系统只认 JSON tool_calls → 适配器补 XML→JSON 转换
	// GAP-20261017-14：文本面兜底统一走 parseTextToolCalls（既有三档 ＋ 裸参数对象 ＋ 多开缺闭）
	if len(res.ToolCalls) == 0 {
		textCalls, rest, _ := parseTextToolCalls(res.Content, face)
		if len(textCalls) > 0 {
			res.ToolCalls = textCalls
		}
		res.Content = rest
	}
	// T1.4 批量几何：从尾窗那一块里取（**拿不到 ⇒ res.Geometry 保持 nil ⇒ 事件流里字段缺席**）。
	// 注：上游"只给 system_fingerprint 不给 timings"也算拿到了几何（g.Any() 为真）；
	//     纯内容块（无 timings/usage/fingerprint）⇒ Parse 什么都认不出 ⇒ 缺席。
	if g, _ := infergeom.Parse(geomTail); g.Any() {
		res.Geometry = &g
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		plan.logResult(res)
		return res, fmt.Errorf("chat: 流读取失败: %w", err)
	}
	res.OutputTokens = len([]rune(res.Content)) / 2
	plan.logResult(res)
	// P0-7 记忆出站剥离(流式):正文剥掉成对 <memory-context>…</memory-context> 标签
	// ★ 2026-12-09（Mr2109 拍「思考吃光额度就加额重试」）：**只重试一次**。
	//   判据：上游 finish_reason=length 且正文为空（思考把额度吃光）⇒ 用 boost ctx 再发一发；
	//   受 ctx/上限钳制（见上面 max_tokens 那处），重试成功才采纳，仍失败就照原样如实返回。
	//   重试那一发 **onDelta 传 nil**（不把重复思考再喷给界面），只取最终结果。
	if res != nil && res.Finish == "length" && strings.TrimSpace(res.Content) == "" && ctxBudgetBoost(ctx) < 2 {
		if r2, e2 := c.InferStream(withBudgetBoost(ctx, 2), model, sysPrompt, msgs, nil, tools...); e2 == nil && r2 != nil {
			if strings.TrimSpace(r2.Content) != "" || r2.Finish != "length" {
				r2.BudgetBoosted = true
				return r2, nil
			}
		}
	}
	res.Content = StripMemoryContextBlock(res.Content)
	return res, nil
}

// parseChatResultTolerant — 容错解析（node-a llama-server 对含 tool_calls 响应固定截断——issue-3889 同类）
// 截断点在 timings/usage 处——content/reasoning_content/tool_calls 已完整——字符串提取
// 标准解析失败时调用（故障自愈——不因尾部截断丢整个响应）
func parseChatResultTolerant(raw []byte, face *toolFace) *InferResult {
	s := string(raw)
	res := &InferResult{}
	// content（跳过 null）
	if i := strings.Index(s, `"content":"`); i >= 0 {
		if v := extractJSONString(s[i+len(`"content":"`):]); v != nil {
			res.Content = *v
		}
	}
	// reasoning_content
	if i := strings.Index(s, `"reasoning_content":"`); i >= 0 {
		if v := extractJSONString(s[i+len(`"reasoning_content":"`):]); v != nil {
			res.Reasoning = *v
			res.ReasoningTokens = len([]rune(res.Reasoning)) / 4
		}
	}
	// tool_calls（name + arguments）
	for _, tc := range extractToolCallsTolerant(s) {
		args := map[string]any{}
		_ = json.Unmarshal([]byte(tc.Function.Arguments), &args)
		res.ToolCalls = append(res.ToolCalls, agent.ToolCall{
			ID: tc.ID, Name: tc.Function.Name, Args: args, RawArgs: tc.Function.Arguments,
		})
	}
	// P4-45 XML fallback（example-35b-v2 训练格式——content 里 <tool_call>）
	// GAP-20261017-14：统一走 parseTextToolCalls（三档 ＋ 裸参数对象 ＋ 多开缺闭）
	if len(res.ToolCalls) == 0 {
		textCalls, rest, _ := parseTextToolCalls(res.Content, face)
		if len(textCalls) > 0 {
			res.ToolCalls = textCalls
		}
		res.Content = rest
	}
	res.OutputTokens = len([]rune(res.Content)) / 2
	return res
}

// extractJSONString — 从偏移处提取 JSON 字符串值（处理 \uXXXX 转义）
func extractJSONString(s string) *string {
	var b strings.Builder
	i := 0
	for i < len(s) {
		c := s[i]
		if c == '\\' && i+1 < len(s) {
			n := s[i+1]
			if n == 'n' {
				b.WriteByte('\n')
			} else if n == 't' {
				b.WriteByte('\t')
			} else if n == 'r' {
				b.WriteByte('\r')
			} else if n == '"' {
				b.WriteByte('"')
			} else if n == '\\' {
				b.WriteByte('\\')
			} else if n == 'u' && i+6 <= len(s) {
				// 解析 \uXXXX
				var code int
				if _, err := fmt.Sscanf(s[i+2:i+6], "%04x", &code); err == nil {
					b.WriteRune(rune(code))
					i += 6
					continue
				}
			} else {
				b.WriteByte(n)
			}
			i += 2
			continue
		}
		if c == '"' {
			v := b.String()
			return &v
		}
		b.WriteByte(c)
		i++
	}
	return nil
}

// extractToolCallsTolerant — 字符串扫描提取 tool_calls 数组（截断容错）
// JSON 结构: {"function":{"arguments":"...","name":"ls"},"id":"...","type":"function"}
// type:function 在对象末尾——id/name/arguments 全在其前——统一向前找
func extractToolCallsTolerant(s string) []chatToolCall {
	var out []chatToolCall
	for {
		i := strings.Index(s, `"type":"function"`)
		if i < 0 {
			break
		}
		tc := chatToolCall{Type: "function"}
		head := s[:i]
		// 向后找 id（id 在 type 前）
		if j := strings.LastIndex(head, `"id":"`); j >= 0 {
			tc.ID = firstJSONString(head[j+6:])
		}
		// name（在 arguments 后——从 id 位置向后的范围找）
		if j := strings.LastIndex(head, `"name":"`); j >= 0 {
			tc.Function.Name = firstJSONString(head[j+8:])
		}
		// arguments（嵌套转义最复杂——从 function 开始找）
		if j := strings.LastIndex(head, `"arguments":"`); j >= 0 {
			tc.Function.Arguments = firstJSONString(head[j+13:])
		}
		out = append(out, tc)
		s = s[i+len(`"type":"function"`):]
	}
	return out
}

// firstJSONString — 提取首个 JSON 字符串值（不处理嵌套转义——够用）
func firstJSONString(s string) string {
	var b strings.Builder
	i := 0
	for i < len(s) {
		c := s[i]
		if c == '\\' && i+1 < len(s) {
			n := s[i+1]
			if n == '"' {
				b.WriteByte('"')
			} else if n == '\\' {
				b.WriteByte('\\')
			} else if n == 'n' {
				b.WriteByte('\n')
			} else if n == 'u' && i+6 <= len(s) {
				var code int
				if _, err := fmt.Sscanf(s[i+2:i+6], "%04x", &code); err == nil {
					b.WriteRune(rune(code))
					i += 6
					continue
				}
			} else {
				b.WriteByte(n)
			}
			i += 2
			continue
		}
		if c == '"' {
			return b.String()
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

// parseChatResult — 解析 chat completions 响应（content + reasoning_content 分离 + tool_calls）
func parseChatResult(raw []byte, face *toolFace) (*InferResult, error) {
	var obj struct {
		Choices []struct {
			Message struct {
				Role             string         `json:"role"`
				Content          string         `json:"content"`
				ReasoningContent string         `json:"reasoning_content"`
				ToolCalls        []chatToolCall `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		// node-a 截断容错（tool_calls 响应在 usage 处断——content/tool_calls 完整）
		tol := parseChatResultTolerant(raw, face)
		if tol.Content != "" || len(tol.ToolCalls) > 0 || tol.Reasoning != "" {
			return tol, nil
		}
		return nil, fmt.Errorf("chat: 解析响应失败: %w", err)
	}
	res := &InferResult{}
	if len(obj.Choices) > 0 {
		m := obj.Choices[0].Message
		res.Finish = obj.Choices[0].FinishReason
		res.Content = m.Content
		res.Reasoning = m.ReasoningContent
		if res.Reasoning != "" {
			res.ReasoningTokens = len([]rune(res.Reasoning)) / 4
		}
		// C4b 工具调用（chat 格式 tool_calls）
		for _, tc := range m.ToolCalls {
			args := parseToolArgs(tc.Function.Arguments)
			res.ToolCalls = append(res.ToolCalls, agent.ToolCall{
				ID: tc.ID, Name: tc.Function.Name, Args: args, RawArgs: tc.Function.Arguments,
			})
		}
	}
	// P4-45 XML fallback（example-35b-v2 训练格式——content 里 <tool_call>）
	// GAP-20261017-14：统一走 parseTextToolCalls（三档 ＋ 裸参数对象 ＋ 多开缺闭）
	if len(res.ToolCalls) == 0 {
		textCalls, rest, _ := parseTextToolCalls(res.Content, face)
		if len(textCalls) > 0 {
			res.ToolCalls = textCalls
		}
		res.Content = rest
	}
	res.InputTokens = obj.Usage.PromptTokens
	res.OutputTokens = obj.Usage.CompletionTokens
	if res.OutputTokens == 0 && res.Content != "" {
		res.OutputTokens = len([]rune(res.Content)) / 2
	}
	return res, nil
}

// parseToolArgs — 解析 tool_calls arguments（P4-34 双重转义修复）
// llama-server 流式 arguments 是"被 JSON 转义的 JSON 字符串"（{\"command\":\"ls -la\"}）——
// 单层 Unmarshal 失败（args 空 map → 工具"参数为空"）——先按 JSON 字符串解一层还原真正的 JSON 再解析
func parseToolArgs(raw string) map[string]any {
	args := map[string]any{}
	if raw == "" {
		return args
	}
	if err := json.Unmarshal([]byte(raw), &args); err == nil {
		return args // 正常路径（单层 JSON）
	}
	// 双重转义路径：raw 是 JSON 字符串字面量——解一层得真正 JSON 文本
	var inner string
	if err2 := json.Unmarshal([]byte(raw), &inner); err2 == nil {
		if err3 := json.Unmarshal([]byte(inner), &args); err3 == nil {
			return args
		}
	}
	// 兜底：剥离字面反斜杠（\" → "）
	cleaned := strings.ReplaceAll(raw, `\"`, `"`)
	if err4 := json.Unmarshal([]byte(cleaned), &args); err4 == nil {
		return args
	}
	return args // 解析失败——空参数（工具侧会报参数缺失）
}

// ═══════════════ P4-45 XML 工具调用解析（适配器原则——example-35b-v2 训练格式）═══════════════

// parseXMLToolCalls — 解析模型 XML 工具调用（P4-46/47 适配器原则——多格式兼容）
// 格式1（Hermes JSON——官方）: <tool_call>{"name": "X", "arguments": {"k": "v"}}</tool_call>
// 格式2（多对象并行——模型坏格式）: <tool_call>{"function": "X", "arguments": {...}}, {"name": "Y", ...}</tool_call>——括号平衡逐个提取
// 格式3（旧模板——纯 XML）: <tool_call><function=NAME><parameter=KEY>VALUE</parameter></function></tool_call>
// toolArgs —— 工具调用参数的宽容解码（★ 缺口 GAP-20261019-07）。
//
// 标准形态是对象 `"arguments": {"command": "…"}`；但本地卵实测会发**已拼好的命令串**：
//
//	<tool_call>{"name": "zerg", "arguments": "zerg code find 'x' --path y"}</tool_call>
//
// 以前字段类型是 `map[string]any` ⇒ 解码直接失败 ⇒ 整轮判 bad_format、任务一步不走。
// 现在三态：① 对象 ⇒ 原样；② 字符串且本身是 JSON 对象 ⇒ 解析成对象；
// ③ 字符串但不是 JSON ⇒ 按单工具面的语义包成 `{"command": <串>}`。
type toolArgs map[string]any

func (a *toolArgs) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		if t := strings.TrimSpace(s); strings.HasPrefix(t, "{") {
			var m map[string]any
			if err := json.Unmarshal([]byte(t), &m); err == nil {
				*a = m
				return nil
			}
		}
		*a = map[string]any{"command": s}
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	*a = m
	return nil
}

// toolCallBlock —— 一块工具调用的原文（含开闭标签）与内文。
type toolCallBlock struct{ raw, inner string }

// splitToolCallBlocks —— 按 `<tool_call>` 切块，**块内跳过「落在参数值里」的闭标签**。
//
// 为什么不用非贪婪正则（`(?s)<tool_call>(.*?)</tool_call>`）：参数值里会出现字面闭标签 ——
// 实测 S138X@pc01 的命令串就带着 `'</tool_call>'`，正则在参数中间截断 ⇒ 块成残片 ⇒ 解析失败 ⇒
// 连续两轮同输出 ⇒ 判 bad_format 死（lane 空手）。判据：候选前缀里 `<parameter=` 多于 `</parameter>`
// ⇒ 这个闭标签在参数内，跳过它找下一个；参数都闭合了才认。
func splitToolCallBlocks(content string) []toolCallBlock {
	const open, closeTag = "<tool_call>", "</tool_call>"
	var out []toolCallBlock
	rest := content
	for {
		i := strings.Index(rest, open)
		if i < 0 {
			return out
		}
		body := rest[i+len(open):]
		pos := 0
		for {
			k := strings.Index(body[pos:], closeTag)
			if k < 0 {
				return out // 未闭合：留给 Unclosed 修复器
			}
			k += pos
			cand := body[:k]
			if strings.Count(cand, "<parameter=") <= strings.Count(cand, "</parameter>") {
				out = append(out, toolCallBlock{raw: open + cand + closeTag, inner: cand})
				rest = body[k+len(closeTag):]
				break
			}
			pos = k + len(closeTag) // 闭标签在参数值内 ⇒ 跳过，继续找
		}
	}
}

func parseXMLToolCalls(content string) []agent.ToolCall {
	var out []agent.ToolCall
	for _, m := range splitToolCallBlocks(content) {
		inner := strings.TrimSpace(m.inner)
		// 格式1: 单个 Hermes JSON 对象
		var obj struct {
			Name      string   `json:"name"`
			Function  string   `json:"function"`
			Arguments toolArgs `json:"arguments"`
		}
		if err := json.Unmarshal([]byte(inner), &obj); err == nil && (obj.Name != "" || obj.Function != "") {
			name := obj.Name
			if name == "" {
				name = obj.Function // 兼容 "function" 键（模型并行调用坏格式）
			}
			// 空 arguments 不跳过——无参数工具合法（task_list/fleet_status）——参数有效性由执行层判断
			rawArgs, _ := json.Marshal(obj.Arguments)
			out = append(out, agent.ToolCall{Name: name, Args: map[string]any(obj.Arguments), RawArgs: string(rawArgs), RawCall: m.raw})
			continue
		}
		// 格式2: 多对象（逗号分隔/数组——括号平衡逐个提取）
		objs := extractJSONObjects(inner)
		if len(objs) > 0 {
			parsedAny := false
			for _, rawObj := range objs {
				var o2 struct {
					Name      string   `json:"name"`
					Function  string   `json:"function"`
					Arguments toolArgs `json:"arguments"`
				}
				if err := json.Unmarshal([]byte(rawObj), &o2); err != nil {
					continue
				}
				name := o2.Name
				if name == "" {
					name = o2.Function
				}
				if name == "" {
					continue
				}
				rawArgs, _ := json.Marshal(o2.Arguments)
				out = append(out, agent.ToolCall{Name: name, Args: map[string]any(o2.Arguments), RawArgs: string(rawArgs), RawCall: m.raw})
				parsedAny = true
			}
			if parsedAny {
				continue
			}
		}
		// 格式3: 纯 XML（旧模板）
		reFn := regexp.MustCompile(`<function=([^>\s]+)>`)
		reParam := regexp.MustCompile(`(?s)<parameter=([^>]+)>(.*?)</parameter>`)
		fm := reFn.FindStringSubmatch(inner)
		if len(fm) < 2 {
			continue
		}
		name := strings.TrimSpace(fm[1])
		args := map[string]any{}
		for _, p := range reParam.FindAllStringSubmatch(inner, -1) {
			key := strings.TrimSpace(p[1])
			args[key] = xmlToolParamValue(key, p[2])
		}
		if len(args) == 0 {
			continue // 无参数——无效调用
		}
		rawArgs, _ := json.Marshal(args)
		out = append(out, agent.ToolCall{Name: name, Args: args, RawArgs: string(rawArgs), RawCall: m.raw})
	}
	return out
}

// xmlToolParamValue —— 一条 `<parameter=key>` 的取值。
//
// 2026-11-08（结构化写工具）：`content` / `old` / `new` 是**文件载荷**，逐字都要落盘 ——
// 不能再走 TrimSpace（它会把行首缩进、行尾空格、件尾换行吃掉：patch 的 old 靠缩进逐字匹配，
// 被削掉缩进就永远「未命中」）。这两个键只剥**标签换行约定**那一层：
//
//	<parameter=content>
//	package p
//	…
//	</parameter>
//
// 标签后那个换行是**排版** ⇒ 去一个。`</parameter>` 前那个换行分两档说清：
//   - content（整件）：**留着** —— 文件末尾的换行是内容的一部分（源码缺尾换行会被工具链挑刺）；
//   - old / new（片段）：**去掉一个** —— 片段带尾换行会匹配不上「行内一段」，替换后也会多出一个空行。
//
// 其它参数（command / path / query …）保持旧行为（TrimSpace）—— 改它们会牵动既有解析测试。
func xmlToolParamValue(key, raw string) string {
	switch key {
	case "content", "old", "new":
		if strings.HasPrefix(raw, "\r\n") {
			raw = raw[2:]
		} else if strings.HasPrefix(raw, "\n") {
			raw = raw[1:]
		}
		if key == "content" {
			return raw
		}
		if strings.HasSuffix(raw, "\r\n") {
			raw = raw[:len(raw)-2]
		} else if strings.HasSuffix(raw, "\n") {
			raw = raw[:len(raw)-1]
		}
		return raw
	}
	return strings.TrimSpace(raw)
}

// extractJSONObjects — 括号平衡提取字符串里的所有 JSON 对象（处理逗号分隔的多对象——坏格式兼容）
func extractJSONObjects(s string) []string {
	var out []string
	depth := 0
	inStr := false
	esc := false
	start := -1
	for i, r := range s {
		switch {
		case inStr:
			if esc {
				esc = false
			} else if r == '\\' {
				esc = true
			} else if r == '"' {
				inStr = false
			}
		case r == '"':
			inStr = true
		case r == '{':
			if depth == 0 {
				start = i
			}
			depth++
		case r == '}':
			depth--
			if depth == 0 && start >= 0 {
				out = append(out, s[start:i+1])
				start = -1
			}
		}
	}
	return out
}

// ═══════════ GAP-20261017-14：文本工具调用漏解析（单工具面 ＋ 裸参数对象）═══════════
//
// 实测两会话（chat_20261017_144532_603050 / chat_20261017_153351_9938cd）末轮的 assistant
// content 都是「一句正文 ＋ 一个裸参数对象」，既无 <tool_call> 标签、也无 {name,arguments} 外壳：
//
//	…现在真写加 --yes。\n{"command":"zerg model add … --yes 2>&1 | head -120; echo "RC=$?""}
//
// 旧逻辑（触发条件含 <tool_call> ＋ 只认带 name/function 的对象）⇒ 0 调用、原文当正文交付。
// 另一形态（chat_20261017_123145_b9ae07）是多开缺闭：
//
//	<tool_call>\n<tool_call>…\n{"command":"zerg code find …"}\n</tool_call>
//
// 同根：解析器只认「带名字的外壳」，而工具面收窄到只剩一个 zerg 工具后，模型常只吐参数对象。
// ⇒ 这里补三样本领（既有格式 1/2/3 的行为逐字不变）：
//  ① 标签外（无标签）的裸参数对象：仅当本轮工具面**恰好一个工具**时认归属（多工具面不猜）；
//  ② 标签在但外壳不全（多开缺闭）：从标签块里取出那份参数对象（多份取最后一个可解析的）；
//  ③ 值里带未转义引号（`echo "RC=$?"`）⇒ 逐字保留，不因 JSON 不合法而丢调用。
// 解不出的坏残片**保持原样**（含标签 ⇒ 上游 bad_format 阶梯照旧接管），绝不静默当正文。

// toolFace — 本轮工具面的「唯一工具」（名 ＋ 声明的参数键）。多工具面 ⇒ nil（不猜归属）。
type toolFace struct {
	name  string
	props []string
}

// toolFaceOf — 单个 chat 格式工具 → 面（__temp__ 标记 / 残缺项返回 nil）。
// 与 soleToolFace / promptSoleFace 共用同一套解析（✗ 别在两处各拆一遍 schema）。
func toolFaceOf(t map[string]any) *toolFace {
	if _, isTemp := t["__temp__"]; isTemp {
		return nil
	}
	fn, _ := t["function"].(map[string]any)
	if fn == nil {
		return nil
	}
	name, _ := fn["name"].(string)
	if name == "" {
		return nil
	}
	f := &toolFace{name: name}
	if ps, ok := fn["parameters"].(map[string]any); ok {
		if props, ok2 := ps["properties"].(map[string]any); ok2 {
			for k := range props {
				f.props = append(f.props, k)
			}
		}
	}
	return f
}

// soleToolFace — 从 chat 格式 tools 参数取「恰好一个工具」的面（__temp__ 标记不算工具）。
func soleToolFace(tools []map[string]any) *toolFace {
	var face *toolFace
	n := 0
	for _, t := range tools {
		if _, isTemp := t["__temp__"]; isTemp {
			continue
		}
		f := toolFaceOf(t)
		if f == nil {
			return nil
		}
		n++
		if n > 1 {
			return nil
		}
		face = f
	}
	return face
}

// promptSoleFace — GAP-20261017-15：「提示面工具」的唯一面。
//
// 生产对话路径（P4-46/47 口径）把工具 schema 写进系统提示的 <tools>，请求体**不发** tools 字段
// ⇒ `soleToolFace(nil)` 恒为 nil ⇒ GAP-20261017-14 的「裸参数对象」兜底在生产面**从未生效**
// （实测 chat_20261017_161924_71a510：`{"command":"zerg gate check …"}` 从第 2 轮起 0 调用，
// 正文原样落库、exit_kind=natural）。
//
// 补法只做一件事：请求没带 tools 时，按**提示面**唯一工具补一个 face。
// 「没带」= 变参为空或传了空切片；**传了非空切片**（哪怕里面只有一个 __temp__ 温度标记）一律视为
// 调用方显式声明了本轮工具面（收尾轮就是这样传的）⇒ 不兜底，收尾轮永远不会被认出工具调用。
// 判据仍是「恰好一个工具」——多工具面照旧返回 nil（不猜归属，见 TestLooseToolCalls_NoFaceDoesNotGuess）。
func promptSoleFace() *toolFace {
	tools := BuildToolsParam()
	if face := soleToolFace(tools); face != nil {
		return face
	}
	// ★ 2026-11-04（对话工具面 = [zerg, doc_search]）：面不再唯一，但裸参数对象仍可**按参数名唯一归属**认回来。
	// 做法：只把 zerg 的面交给匹配器 —— argsOnlyFragment / decodeArgsFragment 只认 {"command":… 开头的对象，
	// doc_search 的 {"query":… 首键不匹配 ⇒ 不会被误认成 zerg。
	// 前提是「别的工具都没声明 zerg 的参数名」：一旦出现同名参数（归属真有歧义）⇒ 返回 nil，
	// 宁可不认也不误发（与「多工具面不猜」同一条纪律）。
	var zergFace *toolFace
	zergProps := map[string]bool{}
	var others []*toolFace
	for _, t := range tools {
		f := toolFaceOf(t)
		if f == nil {
			continue
		}
		if f.name == ZergCmdToolName {
			zergFace = f
			for _, p := range f.props {
				zergProps[p] = true
			}
			continue
		}
		others = append(others, f)
	}
	if zergFace == nil {
		return nil
	}
	for _, f := range others {
		for _, p := range f.props {
			if zergProps[p] {
				return nil // 参数名撞车 ⇒ 裸对象归属不可判
			}
		}
	}
	return zergFace
}

// toolCallSpan — 一个 <tool_call> 块（inner = 开闭标签之间；raw = 含标签原文，供剥离）
type toolCallSpan struct{ inner, raw string }

// toolCallSpans — 按开标签切块：缺闭 ⇒ 取到文末；多开 ⇒ 归并成一块（b9ae07 形态）。
func toolCallSpans(content string) []toolCallSpan {
	const open, closing = "<tool_call>", "</tool_call>"
	var out []toolCallSpan
	pos := 0
	for pos < len(content) {
		i := strings.Index(content[pos:], open)
		if i < 0 {
			break
		}
		i += pos
		j := strings.Index(content[i+len(open):], closing)
		end := len(content)
		innerEnd := len(content)
		if j >= 0 {
			innerEnd = i + len(open) + j
			end = innerEnd + len(closing)
		}
		out = append(out, toolCallSpan{inner: content[i+len(open) : innerEnd], raw: content[i:end]})
		if j < 0 {
			break
		}
		pos = end
	}
	return out
}

// argsOnlyFragment — 找**最后一个**参数对象起点（`{"command":` / `{"argv":[` 两种值形态）。
// 刻意不依赖 JSON 合法性：模型常把带引号的 shell 片段原样塞进值里（`echo "RC=$?"`），
// 严格 json.Unmarshal 必失败，而那条调用本身是好的。
//
// ★ GAP-20261101-08：数组值的参数（argv）也要认起点——只认 `"` 开头会让「按根发 argv 数组」
// 的坏格式轮白白判死（模型被告知用 argv，解析面却读不出来）。
func argsOnlyFragment(s string, face *toolFace) (int, string) {
	if face == nil {
		return -1, ""
	}
	best := -1
	for _, p := range face.props {
		for _, pat := range []string{`{"` + p + `":"`, `{"` + p + `": "`, `{"` + p + `":[`, `{"` + p + `": [`} {
			if i := strings.LastIndex(s, pat); i > best {
				best = i
			}
		}
	}
	if best < 0 {
		return -1, ""
	}
	return best, s[best:]
}

// decodeArgsFragment — 参数对象文本 → args（单键：值取到末尾右引号，还原转义）。
//
// ★ GAP-20261101-08：先走**严格 JSON**——argv 是数组，旧的「单键字符串」路子解不了；
// 且结构化参数常与 cwd / stdin_file 同发（多键）。键里出现面外的键 ⇒ 退回旧路子（行为不变）。
func decodeArgsFragment(raw string, face *toolFace) (map[string]any, bool) {
	if face == nil {
		return nil, false
	}
	t := strings.TrimRight(raw, " 	\r\n")
	if !strings.HasSuffix(t, "}") {
		return nil, false
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(t), &m); err == nil && len(m) > 0 {
		known := true
		for k := range m {
			found := false
			for _, p := range face.props {
				if k == p {
					found = true
					break
				}
			}
			if !found {
				known = false
				break
			}
		}
		if known {
			return m, true
		}
	}
	for _, p := range face.props {
		for _, pat := range []string{`{"` + p + `":"`, `{"` + p + `": "`} {
			if !strings.HasPrefix(t, pat) {
				continue
			}
			body := strings.TrimSuffix(t[len(pat):len(t)-1], `"`)
			return map[string]any{p: unescapeJSONString(body)}, true
		}
	}
	return nil, false
}

// unescapeJSONString — 还原 JSON 字符串里的转义（值侧不做严格校验——见 decodeArgsFragment）。
func unescapeJSONString(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case '"':
			b.WriteByte('"')
		case '\\':
			b.WriteByte('\\')
		case '/':
			b.WriteByte('/')
		case 'u':
			var code int
			if i+4 < len(s) {
				if _, err := fmt.Sscanf(s[i+1:i+5], "%04x", &code); err == nil {
					b.WriteRune(rune(code))
					i += 4
					continue
				}
			}
			b.WriteByte('\\')
			b.WriteByte(s[i])
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// ── 形态 D（GAP-20261018-08 · 2026-10-18）：XML 风格调用 ───────────────────────────────────
//
//	<invoke name="zerg"><parameter name="command">zerg fs read …</parameter></invoke>
//
// 病灶（对话真跑 · 已亲核）：模型把调用退化成这段 XML 原文 ⇒ 既有四档（格式1 JSON ／ 格式2 多对象 ／
// 格式3 `<function=X><parameter=K>` ／ 裸参数对象）**都不认** `name="…"` 这种取属性写法 ⇒ 0 调用、
// 原文当正文交付；模型拿不到结果 ⇒ 同一条调用重发两次、文档一篇未改（还叠着 ctx 爆掉）。
//
// ★ 分寸（保守优先 · 拿不准就当文本 ⇒ 一律写进下面四条判据）：
//
//	① **独立成行**：`<invoke` 必须是本行第一个非空白字符（内联在句子里的「…示例：`<invoke …>` 这种格式」
//	   ⇒ 前面同一行有字 ⇒ **不算调用**）；
//	② **不在代码栅栏内**：`<invoke` 之前 ``` 的出现次数为奇数 ⇒ 讲解/举例的栅栏块 ⇒ **不算调用**；
//	③ **成对闭合**：`</invoke>` 必须在场（正则整体匹配，缺闭 ⇒ 一个字都不动，交上游 bad_format 阶梯）；
//	④ **形状合法**：名字是工具名形状 ＋ 至少一个 `<parameter name="…">`（空参数表 ⇒ 不算调用）。
//
// 四条同时成立才抽成 {name,args}；与既有各档**在同一处汇合**（都返回 []agent.ToolCall，由调用方同一出口派发）。
//
// ★ 名字取自模型自述（与格式3 同一条口径）⇒ 不认识的名字由执行层拒，不在这里猜归属。
var (
	// GAP-20261207-13 / 08-01（2026-12-08）：属性等号两侧与闭标签内侧都可能带空白
	// （实测 strata 吐 `<invoke name = "zerg">…</invoke >`）⇒ 只松这两处空白，
	// 四道闸（独立成行 / 非栅栏 / 闭合 / 参数非空）一律不动。
	reXMLInvoke  = regexp.MustCompile(`(?s)<invoke\s+name\s*=\s*"([^"<>]{1,64})"\s*>(.*?)</invoke\s*>`)
	reXMLInvokeP = regexp.MustCompile(`(?s)<parameter\s+name\s*=\s*"([^"<>]{1,64})"\s*>(.*?)</parameter\s*>`)
	reToolNameID = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,63}$`)
)

// xmlInvokeStandsAlone — 判据 ①＋②：块起点必须**独立成行**，且不在 ``` 代码栅栏里。
func xmlInvokeStandsAlone(content string, idx int) bool {
	if idx < 0 || idx > len(content) {
		return false
	}
	before := content[:idx]
	if i := strings.LastIndexByte(before, '\n'); i >= 0 {
		if strings.TrimSpace(before[i+1:]) != "" {
			return false // 同一行前面有字 ⇒ 内联在句子里（讲解/举例常这样）⇒ 当文本
		}
	} else if strings.TrimSpace(before) != "" {
		return false // 首行但前面有字 ⇒ 同上
	}
	return strings.Count(before, "```")%2 == 0 // 栅栏内 ⇒ 当文本
}

// unescapeXMLEntities — 只还原五个基本实体（XML 风格里最常见的转义），其余逐字保留。
func unescapeXMLEntities(s string) string {
	return strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'", "&amp;", "&").Replace(s)
}

// parseXMLInvokeCalls — 形态 D：取所有「四条判据全过」的 XML 风格调用。
// 返回 (calls, 剥掉这些块后的正文, 是否命中)；一条都不命中 ⇒ (nil, content, false)（**原文不动**）。
func parseXMLInvokeCalls(content string) ([]agent.ToolCall, string, bool) {
	var calls []agent.ToolCall
	rest := content
	for _, m := range reXMLInvoke.FindAllStringSubmatchIndex(content, -1) {
		if !xmlInvokeStandsAlone(content, m[0]) {
			continue
		}
		name := content[m[2]:m[3]]
		if !reToolNameID.MatchString(name) {
			continue
		}
		args := map[string]any{}
		for _, p := range reXMLInvokeP.FindAllStringSubmatch(content[m[4]:m[5]], -1) {
			k := strings.TrimSpace(p[1])
			if k == "" {
				continue
			}
			args[k] = strings.TrimSpace(unescapeXMLEntities(p[2]))
		}
		if len(args) == 0 {
			continue // 判据④：空参数表 ⇒ 无效调用（当文本）
		}
		raw := content[m[0]:m[1]]
		calls = append(calls, toolCallFromArgs(name, args, raw))
		rest = strings.Replace(rest, raw, "", 1)
	}
	if len(calls) == 0 {
		return nil, content, false
	}
	return calls, strings.TrimSpace(rest), true
}

// toolCallFromArgs — 参数对象 → 一条工具调用（RawArgs 由 args 序列化，RawCall 存命中原文）。
func toolCallFromArgs(name string, args map[string]any, rawCall string) agent.ToolCall {
	rawArgs, _ := json.Marshal(args)
	return agent.ToolCall{Name: name, Args: args, RawArgs: string(rawArgs), RawCall: rawCall}
}

// parseTextToolCalls — 从正文取工具调用（GAP-20261017-14）。
// 返回 calls（可空）· rest（剥掉已认出调用后的正文）· broken（有「像调用但解不出」的残片）。
func parseTextToolCalls(content string, face *toolFace) ([]agent.ToolCall, string, bool) {
	// 形态 E（2026-12-07 · 实测死法）：`<tool_call>` **只开不闭**（ME 路真跑撞到，5 次即整轮失败、正文全丢）。
	// 必须在取 spans 之前判：未闭合时 spans 可能非空，会先掉进下面的形态 C 而走不到补救。
	if calls, rest, ok := repairUnclosedToolCall(content); ok {
		return calls, rest, false
	}
	spans := toolCallSpans(content)
	if len(spans) == 0 {
		// 形态 D（GAP-20261018-08）：XML 风格 `<invoke name="x"><parameter name="k">v</parameter></invoke>`
		// ★ 只认「独立成行 ＋ 成对闭合 ＋ 形状合法」的块（判据见 parseXMLInvokeCalls 的注释）；
		//   讲解/举例那种内联或栅栏里的标签 ⇒ 一条都不命中 ⇒ 走到下面的既有档，原文不动。
		if calls, rest, ok := parseXMLInvokeCalls(content); ok {
			return calls, rest, false
		}
		// 形态 B：无标签的裸参数对象（只在唯一工具面时认归属）
		start, raw := argsOnlyFragment(content, face)
		if start < 0 {
			return nil, content, false
		}
		if args, ok := decodeArgsFragment(raw, face); ok {
			return []agent.ToolCall{toolCallFromArgs(face.name, args, raw)},
				strings.TrimSpace(content[:start]), false
		}
		// 截断/坏到解不出 ⇒ 裹上标签交给上游 bad_format 阶梯（不静默当正文）
		return nil, strings.TrimSpace(content[:start]) + "\n<tool_call>\n" + strings.TrimSpace(raw) + "\n</tool_call>", true
	}
	// 形态 A：既有三档（格式1 JSON ／ 格式2 多对象 ／ 格式3 纯 XML）——行为逐字不变
	if calls := parseXMLToolCalls(content); len(calls) > 0 {
		return calls, stripXMLToolCalls(content), false
	}
	// 形态 C：标签在、外壳不全（多开缺闭 ／ 只有参数对象）——逐块取最后一份参数对象
	var calls []agent.ToolCall
	rest := content
	for _, sp := range spans {
		_, raw := argsOnlyFragment(sp.inner, face)
		if raw == "" {
			return nil, content, true // 解不出 ⇒ 原样交上游判坏格式
		}
		args, ok := decodeArgsFragment(raw, face)
		if !ok {
			return nil, content, true
		}
		calls = append(calls, toolCallFromArgs(face.name, args, sp.raw))
		rest = strings.Replace(rest, sp.raw, "", 1)
	}
	return calls, strings.TrimSpace(rest), false
}

// stripXMLToolCalls — 从 content 剥离 XML 工具调用（剩纯正文）
func stripXMLToolCalls(content string) string {
	reCall := regexp.MustCompile(`(?s)<tool_call>.*?</tool_call>\s*`)
	return strings.TrimSpace(reCall.ReplaceAllString(content, ""))
}

// dumpPrompt — 按需把"实际发给引擎的请求体"落盘（**诊断专用，默认关闭，绝不常开**）。
//
// 用途：当出现"直连引擎正常、经对话层异常"这类缺陷时，看真实提示才能定性（不猜）。
// 开关：ZERG_DUMP_PROMPT=<文件路径>（追加写，每条带时间戳分隔）。生产环境不设即为零开销。
// 权限：0600（提示里可能含用户内容 ⇒ 不放开）。
func dumpPrompt(data []byte) {
	path := os.Getenv("ZERG_DUMP_PROMPT")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "⚠️ dumpPrompt: open failed: %v\n", err)
		return
	}
	defer f.Close()
	_, _ = f.WriteString("=== " + time.Now().Format(time.RFC3339Nano) + " ===\n")
	_, _ = f.Write(data)
	_, _ = f.WriteString("\n")
}

// DumpInferResult — 按需把「引擎交给内核的终值」落盘（诊断专用，默认关，零开销）。
//
// 用途：区分两种可能 —— ①引擎给的正文本身就带过程叙述（按语义切开即可）；
// ②引擎给的干净而库里脏（说明落库/回传夹带）。开关：ZERG_DUMP_INFER=<文件路径>，权限 0600。
func DumpInferResult(session, content, reasoning string) {
	path := os.Getenv("ZERG_DUMP_INFER")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "⚠️ DumpInferResult: open failed: %v\n", err)
		return
	}
	defer f.Close()
	rec, _ := json.Marshal(map[string]any{
		"ts": time.Now().Format(time.RFC3339Nano), "session": session,
		"content": content, "reasoning": reasoning,
		"content_bytes": len(content), "reasoning_bytes": len(reasoning),
		"content_head": firstN(content, 160),
	})
	_, _ = f.Write(append(rec, '\n'))
}

// firstN — 取前 n 个字符（按 rune 截，避免切坏多字节）
func firstN(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// writeToolNames — 写面工具名（命中任一 ⇒ 本轮算「有写盘」）。
// 覆盖：zerg fs write / zerg dev edit / patch_file / write_file / fs_write / fs_patch。
var writeToolNames = map[string]bool{
	"fs_write":   true,
	"fs_patch":   true,
	"write_file": true,
	"patch_file": true,
}

// hasWriteTool — 本轮工具面里有没有写面工具（tools 是 chat 格式 []map[string]any）。
func hasWriteTool(tools ...[]map[string]any) bool {
	for _, group := range tools {
		for _, t := range group {
			name, _ := t["name"].(string)
			if writeToolNames[name] {
				return true
			}
		}
	}
	return false
}

// applyNoWriteBeat — 「先落件再验证」硬节拍：
//   - 本轮有写面工具 ⇒ 计数清零，原样返回 sysPrompt；
//   - 本轮无写面工具 ⇒ 计数+1；达到 noWriteBeatAfter 时在系统提示尾部追加硬指令。
//
// 会话 ID 从 ctx 取（SessionIDFromCtx）；空 ID 用 "" 作桶键（单会话退化）。
func (c *ChatInfer) applyNoWriteBeat(ctx context.Context, sysPrompt string, tools ...[]map[string]any) string {
	// ★ 2026-12-09（T26X 复核）：**加额重试那一发不走硬节拍** ——
	//   节拍是「连续无写盘轮数」的计数，重试同一轮再记一次会把它算成两轮（假加速触发硬指令）。
	if ctxBudgetBoost(ctx) > 1 {
		return sysPrompt
	}
	sid := SessionIDFromCtx(ctx)

	c.noWriteMu.Lock()
	defer c.noWriteMu.Unlock()

	if c.noWriteBeat == nil {
		c.noWriteBeat = make(map[string]int)
	}

	if hasWriteTool(tools...) {
		delete(c.noWriteBeat, sid)
		return sysPrompt
	}

	c.noWriteBeat[sid]++
	n := c.noWriteBeat[sid]
	if n >= noWriteBeatAfter {
		return sysPrompt + fmt.Sprintf("\n\n【硬节拍】你已连续 %d 轮只读——本轮必须先用 zerg fs write 或 patch 落一个文件，再做验证。", n)
	}
	return sysPrompt
}

// noWriteBeatCount — 测试/观测用：取某会话当前连续无写盘轮数（带锁）。
func (c *ChatInfer) noWriteBeatCount(sid string) int {
	c.noWriteMu.Lock()
	defer c.noWriteMu.Unlock()
	return c.noWriteBeat[sid]
}

// repairUnclosedToolCall —— 形态 E：`<tool_call>` 只开不闭时的**最小**补救（2026-12-07）。
//
// 为什么做：真跑实测（ME 路）模型吐出完整 `<function=zerg>` ＋ 闭合的 `<parameter=…>`，
// 只差一个 `</tool_call>` ⇒ 被当坏格式；连撞 5 次后整轮 `tool_call_parse_failed`，正文全丢。
// 为什么只补标签：参数/函数名一律不猜 —— 缺任一完整要素就返回 ok=false，交回 bad_format 阶梯。
func repairUnclosedToolCall(content string) ([]agent.ToolCall, string, bool) {
	i := strings.LastIndex(content, "<tool_call>")
	if i < 0 || strings.Contains(content[i:], "</tool_call>") {
		return nil, content, false
	}
	tail := content[i:]
	if !strings.Contains(tail, "<function=") || !strings.Contains(tail, "</parameter>") {
		return nil, content, false
	}
	repaired := content + "\n</tool_call>"
	calls := parseXMLToolCalls(repaired)
	if len(calls) == 0 {
		return nil, content, false
	}
	return calls, strings.TrimSpace(stripXMLToolCalls(repaired)), true
}
