// Package loopcore — 对话工具循环内核（2026-09-05 第一步: 对话循环两份合一）
// 单一循环实现——流式回调可选注入（nil = 非流式行为）——后续 CA/Flow 换装此内核
// 沉淀自 chat_handlers.go 流式循环（五重防护/心跳/引导收尾）+ chat_tools.go RunToolLoop（历史版本）
package loopcore

import (
	"context"
	"time"
)

// Response — 模型响应（内核自有类型——调用方适配）
type Response struct {
	Content     string
	Reasoning   string
	ToolCalls   []ToolCall
	Finish      string
	TotalTokens int64
	// PromptTokens —— 引擎**回报**的 prompt_tokens（本轮模型实收；0 ＝ 引擎没回，调用方须回落估算）。
	// ★ 2026-11-10（task-1794116303002373000）：此前内核只留总量，压缩触发判据只能拿本地估算，
	//   实测同一时刻三个数差得很远（干跑估算 152,724 / 运行期估算 97,677 / 模型实收 338,033 字节）⇒ 阈值失真。
	PromptTokens int
	EmptyShells  bool // 本轮收到 >0 条 tool_call 但一条有名字都没有
}

// ToolCall — 工具调用（内核自有）
type ToolCall struct {
	ID      string
	Name    string
	Args    map[string]any
	RawArgs string
}

// ToolGater — 安全门接口（内核自有——agent.ToolGater 同构）
type ToolGater interface {
	Check(toolName, args string, agentName string) (Decision, error)
}

// Decision — gate 决策
type Decision struct {
	Action  string
	Message string
}

// Infer — 模型调用抽象
// deltaType: "reasoning"/"output"——text: 增量文本
//
// onDelta 契约（2026-09-16 主控 panic 事故后写明，见 delta.go）：
//   - 内核经 Deps.callInfer 统一出口调用，**永远不传裸 nil** —— 无增量消费者的收尾轮传
//     NoopDelta（非 nil、调用安全、不产出任何 delta）。
//   - 实现方**仍应**对 onDelta 判 nil（别的调用方可能直接调本函数），包装可选回调时更必须
//     保留 nil 语义（真 nil 跳过 / 非 nil 原样透传），不得无条件调用。
type Infer func(ctx context.Context, model, sysPrompt string, msgs []map[string]any,
	onDelta func(deltaType, text string), tools []map[string]any) (*Response, error)

// ToolExec — 工具执行抽象（返回 content/error/duration）
type ToolExec func(ctx context.Context, name string, args map[string]any) (content, duration string, execErr error)

// EventSink — 循环事件回调（SSE 透传/日志——可 nil）
// event: tool_start/tool/tool_ping/retry/retry_done/loop_hint/compacting
type EventSink func(event, payload string)

// Config — 循环配置
type Config struct {
	MaxRounds      int           // 最大轮数（对话 10）
	WallClock      time.Duration // 总墙钟（对话 600s——0=不限）
	MaxTotalTokens int           // 累计 token 上限（0=不限）
	// BudgetFloor —— 时间预算闸的安全底：剩余墙钟 < 本轮预估 + 此值 ⇒ 不开新轮、转收尾。
	// 零值 = 闸不启用（安全侧默认：新增调用方不传就不会被闸介入）。
	// 上限须 < RoundTimeoutFor(model)，否则「留给最后一轮的时间」比一整轮还长（逻辑错）。
	BudgetFloor   time.Duration
	RoundTimeout  time.Duration // 单轮推理限时（对话 120s——0=不限）
	KeepRecent    int           // 上下文轻量化保留最近 N 条原文（不再一刀切压成 N 条）
	CompactBudget int           // 压缩**触发线**（token）：整史用量 ≥ 它才真压（= 可用窗口 × 比例）
	// LastPromptTokens —— **上一轮引擎回的 prompt_tokens**（真值，GAP-20261124-04）。
	// ★ 为什么必须用真值：本地估算（EstimateTokens）在中文/工具回执混排时实测少算一半以上
	//   （同一会话估值 226663、压缩器量到 104625、阈值 109589 ⇒ 永远 below_threshold 空转 ⇒
	//   连压 2 次后 compression_exhausted，285KB 会话报废）。
	//   0 = 未知（首轮 / provider 不报 usage）⇒ 回退估算。
	LastPromptTokens int
	// CompactWindow —— 压缩**目标窗口**（token）= 发送面的可用窗口（ctx − system − tools − out − 余量）。
	// ★ 2026-11-07：此前这两件事共用一个字段（CompactBudget），调用方把「触发线」传了进来，
	//   压缩引擎又把它当「目标窗口」用 ⇒ 32K 的待压切片去比 111K 的窗口比例闸，恒不撞线、恒 result=none。
	//   <=0 ⇒ 回落 CompactBudget（旧行为，别处调用方不受影响）。
	CompactWindow int
	// ★ 2026-11-04（压缩·02）：阈值按「可用窗口」算，而不是写死 32000。
	//   ContextWindow = 模型上下文窗口（0 ⇒ 未知，按 compactDefaultBudget 当窗口）
	//   FixedOverhead = system 提示 + 工具定义的 token（0 ⇒ 不扣）
	ContextWindow int
	FixedOverhead int
	WorkDir       string // 工具工作目录（ChatToolsWorkDir）
	// MaxReadOnlyConcurrent —— 一轮内最多允许多少「只读工具调用」并发（2026-11-18·雏形）。
	// 0=关，保持今天串行行为；>0=本轮只读工具调用最多这么多并发。
	// ★ 本片只加字段，不接线（loop 里尚未读此字段）。
	MaxReadOnlyConcurrent int
	// ── StepDriven（按步驱动 · P1 结构层）：这些字段空 = 未启用（零回归）；默认不接线。
	StepN         int           `json:"-"` // 当前步号（1 起）
	StepWallClock time.Duration `json:"-"` // 单步墙钟预算（0=不限）
	ArtifactPath  string        `json:"-"` // 当前步产物路径（供 D3 基线比对）
}

// PersistRecord — 逐步落库的一条记录（压缩·12 方案 B）。
// 一条 = loop 里**一条消息**（assistant 工具调用 / tool 结果），写完立刻可被读回。
// Step 是本次运行内 1 起、单调递增（一条消息一步）—— 落库进 messages.step_index；
// Round 是所属 loop 轮次（与 checkpoint 的 StepIndex 同口径，便于对齐压缩边界）；
// Content 是**原文**（存储态一字不改、不裁剪、不包装）；
// Meta 是辅助字段（tool_call_id / tool_name / tool_calls），不参与正文。
// 落库失败语义由内核统一：**重试一次**，仍失败 ⇒ 整轮失败并报错（不静默吞）。
type PersistRecord struct {
	Step    int
	Round   int
	Role    string
	Content string
	Meta    map[string]any
}

// Deps — 依赖注入
type Deps struct {
	Infer        Infer
	Exec         ToolExec         // nil = 不执行工具（纯对话）
	Gate         ToolGater        // 安全门（可 nil）
	Tools        []map[string]any // 工具定义（chat 格式——nil=纯对话）
	Events       EventSink        // 事件回调（可 nil）
	HermesRaw    bool             // 工具结果回传用 Hermes <tool_response> 包装（对话模式）
	Hooks        Hooks            // 渐进式常驻/错误桶钩子（可零值——chat 包适配注入）
	Terminator   Terminator       // 终止仲裁（可 nil——nil=模型无工具调用即自然终止）
	OnToolResult OnToolResult     // 工具结果钩子（可 nil——CA 侧产出验证）
	// RequireRepoDelivery —— 调用方**声明**「本轮交付物必须是落到仓内的件」（GAP-20261203-01 · 2026-12-04）。
	// 空 = 不声明 ⇒ 第四路只由「完成态落件自报 + 仓内路径」触发，行为与三路版逐字一致（零回归）。
	// 为什么由调用方声明而不是内核猜：猜会造红（门里纪律：无客观口径强做 = 造假红）。
	RequireRepoDelivery bool
	// OnCompactDone —— 压缩成功后回调（可 nil）。2026-11-25：让会话侧能落一行 compact-log 快照。
	// 病态：loopcore 压缩路径成功但从不写 compact_snapshots ⇒ `chat compact-log` 恒 0 行，
	// 用"有没有边界"判断压没压过 = 不可信（真机实测压成功仍 0 行）。
	// Expect —— ★ 2026-12-10（设计稿 v0.4 · D3）：任务类型声明（"read" / "write" / ""）。
	//   只读任务以「结论完整 + 有据」交付，不看写盘；缺省空串 ⇒ 按 write 判（旧行为）。
	//   取值来源：任务书的 expect 字段；本轮先由环境变量 `ZERG_EXPECT` 接线（最小可验证路径）。
	Expect string
	// ReadOnly —— 只读会话（执行面只放读取面）：不适用「写盘」作进展判据
	//   （★ 2026-12-15 Mr2109：只读会话「16 轮/32 调用 零写盘」空转闸必杀正当调研 ⇒ 只读豁免）。
	ReadOnly      bool
	OnCompactDone func(before, after int, mechanism string)
	// ★ 2026-12-10（父代）：BLK 片曾把签名加 `indexGenerated bool` 但**没人传、没人用** ⇒
	//   主构建直接红（compress_wire.go:885 与 chat_handlers 三处回调都是 3 参）。
	//   先回退保绿；打通「是否有索引段」要同时改这三处 + 在 compress_wire 算 res 侧，另立片。
	// OnCompactStart —— 压缩真正开始前回调（可 nil）。GAP-20261125-02：压缩是一次性
	// apply，期间不发轮内事件 ⇒ 心跳停摆，调用侧据此把租约标记为「压缩中」，
	// 让 `zerg chat turns` 把它和真卡死区分开。压缩收尾（compact_result）后调用方清回。
	OnCompactStart func()
	// ── B 项⑥（B6）成员产出引用命中校验（接线与口径见 output_claims.go）──
	// OutputClaims —— 交付轮给出的**引用/断言**（{主张, 依据=回执ID, 片段}），在产出的那一刻逐条过既有裁决。
	// 空 = 本轮**没有引用载体** ⇒ 产出口不判引用、行为与接线前逐字节一致（现网全部如此 ⇒ 零回归）。
	// ★ GAP-20261018-01 起：空 ⇒ 内核先用 DeriveClaims 从正文派生「声称成功∧点名 zerg 命令」类主张
	//   （output_claims_derive.go）；派生为空 ⇒ 仍不判。非空 ⇒ 派生不覆盖，调用方说了算。
	// 为什么由调用方给、而不是从产出正文里猜格式：引用块格式由**受控解码/合成工具**保证
	// （设计稿 v1.2.2 §第1步/§Q5），该载体尚未落地 ⇒ 本批**不发明**一套格式（待定项见文件头）。
	OutputClaims []Claim
	// MustSurvive —— 压缩后**必须仍在**的约束（会话约束登记表注入；nil = 不校验）。
	// 为什么由调用方给：约束登记表在 chat 包，而 loopcore 不能 import chat（测试成环）。
	MustSurvive func() []string
	// PersistMsg —— 逐条落库钩子（压缩·12 方案 B；nil = 不落，行为不变）。
	// **默认开**；ZERG_LOOP_PERSIST=off 退回整轮批量（见 run.go loopPersistEnabled）。
	// 返回 error ⇒ 内核对**同一条**重试一次，仍失败则整轮直接失败并报错（绝不静默吞）。
	PersistMsg func(rec PersistRecord) error
	// PersistVerdictNotice —— 非 delivered 时把内核判定落进会话（默认关：既有落库次数语义不变）。
	// 开了才多一条 system 记录，供下一轮模型看见自己的账（C5）。
	PersistVerdictNotice bool
	PromptTokens         int // 上一轮引擎回报的 prompt_tokens；0 ＝ 没有/未回报 ⇒ 判据须回落估算
	// CWD —— 产出引用的**文件解析根**（第二半硬核 `文件:行` 用；口径见 claims_numbers.go）。
	// 只读用途：判 root 下该件是否存在 + 行号是否超界，✗ 不写盘、✗ 不改任何状态。
	// 空 ⇒ 只核 `rc=N`、不判文件引用（解析不了根就不猜；调用方零改动时行为与接线前一致）。
	CWD string
	// T1.2 观测：会话 id（**只用于观测**）。内核侧的拒绝分支（工具被隐藏 ⇒ 不执行）要能落观测面，
	// 且要挂上会话的 trace/span 骨架；空串=无会话（骨架缺席，不编造）。
	Session string

	// ── T5.5 检查点（每步快照 + 耐久分档 + 版本标记；见 checkpoint.go）──
	//
	//	Checkpoints —— 检查点存储；**非 nil 且 RunID 非空**才写（少了任何一个：宁可不写，
	//	              也不写一份"归不了属/取不回来"的快照）。
	//	RunID       —— 检查点归属（与 Session 分开：一个会话可以跑多轮 run，恢复点属于 run）。
	//	Resume      —— 恢复入口：非 nil ⇒ 从该快照继续（消息/轨迹/已完成步数都来自它）。
	//	              **恢复必须与 T5.6 的 Lease 一起用** —— "并发两次恢复 ⇒ 效果恰好一次"
	//	              靠的是 lease 前置门 + 完成判定，不是靠快照本身。
	Checkpoints *CheckpointStore
	RunID       string
	Resume      *Snapshot

	// ── T5.6 并发恢复互斥：session 级 lease（**执行前置门**；见 lease.go）──
	//
	//	Lease    —— 非 nil 且 Session 非空 ⇒ 在**任何节点执行之前**先认领该会话；
	//	            认领失败 ⇒ 立即返回（ExitKind="lease_rejected"，一条节点都不执行）。
	//	Holder   —— 认领者标识（空 ⇒ host/pid 兜底：不猜"我是谁"，也绝不空着当认领成功）。
	//	LeaseTTL —— 租约时长（≤0 ⇒ DefaultLeaseTTL）。
	Lease    *LeaseStore
	Holder   string
	LeaseTTL time.Duration

	// Now —— 时钟注入（nil = time.Now）：只用于租约/快照的时间戳，**不参与任何判定**
	//（判据一律来自显式输入，与 T5.9 审计层同一纪律）。
	Now func() time.Time
}

// Hooks — 渐进式常驻钩子（chat.ToolRuntime 的行为接口——内核不依赖 chat 包）
type Hooks struct {
	IsHidden      func(name string) bool                           // 工具是否被隐藏（3 次 exec 失败）
	RecordOutcome func(name, errType, errMsg string) (hint string) // 成败记录（返回提示或空）
	SearchStreak  func(query string) (count int, forceHint string) // 重复搜索计数（返回次数+强制提示或空）
}

// Result — 循环结果
type Result struct {
	// FirstRoundWroteFile —— 本次运行的第 1 轮里是否有「写类工具调用成功」。
	// 供上层判「有没有先拆解再动手」（C4 首轮只拆解闸）：首轮就写盘且 steps 未拆 ⇒ 作废重派。
	// 口径与 totalWritesOK 同一个写类闭集（behaviorobs.IsWriteTool / isWriteSubcommandCall）。
	FirstRoundWroteFile bool
	// RepoWritesOK —— 写成功里**落点在仓内**的次数（第四路读数，GAP-20261203-01 · 2026-12-04）。
	// 与写成功总数分开记：写到 scratch / 任务目录 / state 文件不算落件（口径见 repo_delivery.go）。
	RepoWritesOK int
	// RepoWrites —— 仓内落件的相对路径清单（收口用它填 `deliver_evidence`；✗ 自报不许顶数）。
	RepoWrites []string
	Content    string
	Reasoning  string
	ToolCalls  []ToolCall
	Finish     string
	Usage      struct {
		TotalTokens int64
		// PromptTokens —— 引擎回报的 prompt_tokens 累计（0 ＝ 一次都没收到 ⇒ 调用方须回落估算）。
		// ★ 2026-11-10（task-1794116303002373000）：落库面只认总量，压缩触发只能拿估算 ⇒ 阈值失真。
		PromptTokens int
	}
	Traces   []Trace
	ExitKind string // natural/bad_format/wall_clock/round_timeout/upstream_timeout/stream_broken/loopguard_escalate/empty_args/no_progress/max_rounds/lease_rejected/already_done/unknown
	// ExitReason —— 兜底回填（ExitKind 原本为空 = 未定）时**凭什么**判成这个终局。
	// 空 = 循环内直接标的（证据明确，不需要解释）；非空 = 兜底判据；unknown 时即「为何判不出」。
	ExitReason string
	// ── StepDriven（按步驱动 · P1 结构层）：这些字段空 = 未启用（零回归）；默认不接线。
	StepDone     bool // 本步是否判 done（D16：本步 writeOK==0 ⇒ 不得 done）
	StepDegraded bool // 本步是否 degraded（partial）
	// 交付判别（多视角合判：内核退出原因 × 写盘行为 × 无据断言）—— 不是单看一路就下结论
	DeliveryVerdict string // delivered / partial / undelivered
	DeliveryReason  string // ok / no_write / no_write_no_evidence / unsupported_claims / interrupted / no_repo_delivery（第四路 · GAP-20261203-01）
	DeliveryLine    string // 一行判词：三路读数并列
	Err             string // 模型调用失败（重试后仍败）——非空=异常终止
	// CheckpointErr —— T5.5：某一步的快照**没写成**（磁盘满/权限/刷盘失败）。
	// 为什么不把它塞进 Err 让整轮失败：快照写不成不该改变循环的行为（它不是新的失败模式），
	// 但也**绝不静默** —— 调用方据此知道"这个 run 的恢复点不成立"（并已同步发 checkpoint_failed 事件）。
	CheckpointErr string
}

// Terminator — 终止仲裁接口（内核在模型无工具调用时征询——CA 传契约判定/对话传 nil=自然终止）
// OnNoToolCall 返回 (终止?, 终止后追加给模型的引导消息——空=不追加)
type Terminator interface {
	OnNoToolCall(result *Response) (done bool, feedback string)
}

// OnToolResult — 工具结果钩子（CA 侧验证文件真实存在→verifiedOutput 等定制点）
type OnToolResult func(tc ToolCall, content string, execErr error)

// Trace — 工具轨迹（落库）
type Trace struct {
	Round    int    `json:"round"`
	CallID   string `json:"call_id"`
	Name     string `json:"name"`
	Args     string `json:"args"`
	Result   string `json:"result"`
	Error    string `json:"error,omitempty"`
	Duration string `json:"duration,omitempty"`
	// ExitCode 工具真退码；无来源时恒 0（exec 层未捕获进程退出码，chat_handlers.go:1956 据此回读）。
	ExitCode int `json:"exit_code,omitempty"`
}
