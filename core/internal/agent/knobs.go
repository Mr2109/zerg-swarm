package agent

// knobs.go — GAP-20260927-232：内核 internal 面的运行旋钮登记表。
//
// 病灶：51 处运行旋钮全是编译期常量，命令树里能直接写的 = 0 条 ⇒ 出事只能改源码重编。
// 本件只做**内核 internal 面那一半**（命令面写面归 `core/cmd/zerg` = L2 路；同 `-211` 另一面）：
// 建一张「旋钮表」——每个旋钮记 名字 / 现值 / 出处(件:行) / 有没有面，并配一条判据
// （`knobs_test.go`）：「扫描面内新增编译期常量旋钮必须在本表登记，否则测试红」。
// ★ 本表**不改任何旋钮语义**（51 处语义本批不动）。
// ★ 覆盖扩展（GAP-20260927-232 leg③ · 第二批 · 2026-10-05）：扫描面由最初 6 件扩到
// `core/internal/agent` 与 `core/internal/gateway` 两包里**带顶层运行旋钮的全部件**
// （名单见 knobs_test.go 的 knobsFiles）；本表随之补齐，逐条 `Face:"无面"` = 设计为编译期常量。

// Knob — 一个运行旋钮的登记行。
type Knob struct {
	Name string // 旋钮名（稳定标识：<面>.<常量名>）
	// ★ 2026-10-26（task-…1316006000）：出处从「件:行」改为「件 + 符号 + 表达式」。
	//   病根：66 条里**29 条的行号已经漂了**（44%），且没有任何判据会报 —— 登记表在静默说谎。
	//   现在不存行号，判据 TestKnobsAnchorsResolve 按符号在 File 里找唯一声明，
	//   再把该声明的右值**打印回文本**与 Expr 逐字比 ⇒ 既免疫行漂移，又能抓到「值变了没改表」。
	//   Current 字段同时删除：它与源码是两份真源、且全仓无消费面（只有登记表自己用）。
	File   string // 声明所在件（相对仓根）
	Symbol string // 声明的标识符
	Expr   string // 源码里的右值表达式原文（gofmt 形态，空白归一）
	Face   string // 面：只读面 / 写面（未开放）/ 无面（设计为编译期常量）
	Note   string // 说明
}

// knobs — 内核 internal 面旋钮登记表（GAP-20260927-232）。值域以源码现读为准；
// 出处行号随源码变动须同步（判据 `TestKnobsRegistered` 只查「有没有登记」，不查行号）。
var knobs = []Knob{
	// ── agent 包（调度/worker/遍历/退避/容器） ──
	{Name: "scheduler.defaultMaxWorkers", File: "core/internal/agent/scheduler.go", Symbol: "defaultMaxWorkers", Expr: "2", Face: "无面", Note: "调度默认并发上限（另有 workers.yaml 覆盖）"},
	{Name: "scheduler.defaultCooldown", File: "core/internal/agent/scheduler.go", Symbol: "defaultCooldown", Expr: "30 * time.Second", Face: "无面", Note: "失败重派冷却"},
	{Name: "scheduler.maxRetries", File: "core/internal/agent/scheduler.go", Symbol: "maxRetries", Expr: "3", Face: "无面", Note: "死信阈值"},
	{Name: "scheduler.pollInterval", File: "core/internal/agent/scheduler.go", Symbol: "pollInterval", Expr: "5 * time.Second", Face: "无面", Note: "轮询间隔"},
	{Name: "scheduler.workersConfigPath", File: "core/internal/agent/scheduler.go", Symbol: "workersConfigPath", Expr: "\"config/workers.yaml\"", Face: "无面", Note: "并发配置文件路径"},
	{Name: "worker.workerTimeout", File: "core/internal/agent/worker.go", Symbol: "workerTimeout", Expr: "10 * time.Minute", Face: "无面", Note: "worker 执行超时"},
	{Name: "worker.maxRetryBeforeDead", File: "core/internal/agent/worker.go", Symbol: "maxRetryBeforeDead", Expr: "3", Face: "无面", Note: "重试上限（超过标记 dead）"},
	{Name: "worker.cooldownDuration", File: "core/internal/agent/worker.go", Symbol: "cooldownDuration", Expr: "30 * time.Second", Face: "无面", Note: "worker 失败冷却"},
	{Name: "walk.walkMaxEntries", File: "core/internal/agent/walkbudget.go", Symbol: "walkMaxEntries", Expr: "200000", Face: "无面", Note: "单次遍历条数上限"},
	{Name: "walk.walkMaxDur", File: "core/internal/agent/walkbudget.go", Symbol: "walkMaxDur", Expr: "20 * time.Second", Face: "无面", Note: "单次遍历时间上限"},
	{Name: "recovery.DefaultMaxRetries", File: "core/internal/agent/recovery.go", Symbol: "DefaultMaxRetries", Expr: "3", Face: "无面", Note: "恢复默认重试"},
	{Name: "recovery.DefaultBaseBackoff", File: "core/internal/agent/recovery.go", Symbol: "DefaultBaseBackoff", Expr: "2 * time.Second", Face: "无面", Note: "退避基数"},
	{Name: "docker.defaultImage", File: "core/internal/agent/docker_worker.go", Symbol: "defaultImage", Expr: "\"zerg-dev\"", Face: "无面", Note: "默认镜像名"},
	{Name: "docker.defaultTimeout", File: "core/internal/agent/docker_worker.go", Symbol: "defaultTimeout", Expr: "10 * time.Minute", Face: "无面", Note: "容器执行超时"},
	{Name: "docker.defaultNetwork", File: "core/internal/agent/docker_worker.go", Symbol: "defaultNetwork", Expr: "\"host\"", Face: "无面", Note: "容器网络模式"},
	{Name: "docker.agentBinaryInHost", File: "core/internal/agent/docker_worker.go", Symbol: "agentBinaryInHost", Expr: "\"/tmp/zerg-agent-linux-arm64\"", Face: "无面", Note: "宿主机 zerg-agent 路径"},
	{Name: "docker.agentBinaryInCont", File: "core/internal/agent/docker_worker.go", Symbol: "agentBinaryInCont", Expr: "\"/zerg-agent\"", Face: "无面", Note: "容器内 zerg-agent 路径"},
	// ── gateway 包（熔断/会话/端口） ──
	{Name: "gateway.circuitCooldown", File: "core/internal/gateway/gateway.go", Symbol: "circuitCooldown", Expr: "30 * time.Second", Face: "无面", Note: "熔断自动恢复冷却"},
	{Name: "gateway.circuitFailThreshold", File: "core/internal/gateway/gateway.go", Symbol: "circuitFailThreshold", Expr: "8", Face: "无面", Note: "熔断失败阈值"},
	{Name: "gateway.healthyTripLimit", File: "core/internal/gateway/gateway.go", Symbol: "healthyTripLimit", Expr: "10", Face: "无面", Note: "健康跳闸上限"},
	{Name: "gateway.staleResidentTTL", File: "core/internal/gateway/gateway.go", Symbol: "staleResidentTTL", Expr: "30 * time.Second", Face: "无面", Note: "「自称驻留、实际 model not available」机器的隔离期（2026-12-07 补登记）"},
	{Name: "gateway.startupGrace", File: "core/internal/gateway/gateway.go", Symbol: "startupGrace", Expr: "30 * time.Second", Face: "无面", Note: "启动宽限"},
	{Name: "gateway.sessionTTL", File: "core/internal/gateway/gateway.go", Symbol: "sessionTTL", Expr: "30 * time.Minute", Face: "无面", Note: "会话 TTL"},
	{Name: "gateway.maxSessionBindings", File: "core/internal/gateway/gateway.go", Symbol: "maxSessionBindings", Expr: "512", Face: "无面", Note: "绑定表硬上限（O-7）"},
	{Name: "gateway.maxSessionTokens", File: "core/internal/gateway/gateway.go", Symbol: "maxSessionTokens", Expr: "131072", Face: "无面", Note: "会话 token 上限"},
	{Name: "gateway.defaultAgentPort", File: "core/internal/gateway/gateway.go", Symbol: "defaultAgentPort", Expr: "config.DefaultAgentPort", Face: "无面", Note: "子端默认端口"},
	// ── agent 包（本批补齐：bash 输出 / 回合上限 / 热记忆 / 网络检索缓存 / 改端口） ──
	{Name: "bash.bashOutLimit", File: "core/internal/agent/bash_v101.go", Symbol: "bashOutLimit", Expr: "6000", Face: "无面", Note: "bash 默认输出上限（弱模型防淹没）"},
	{Name: "bash.bashHeadLimit", File: "core/internal/agent/bash_v101.go", Symbol: "bashHeadLimit", Expr: "2000", Face: "无面", Note: "bash 头部保留"},
	{Name: "bash.bashTailLimit", File: "core/internal/agent/bash_v101.go", Symbol: "bashTailLimit", Expr: "4000", Face: "无面", Note: "bash 尾部保留（错误/日志终点常在尾）"},
	{Name: "maxturns.DefaultMaxTurns", File: "core/internal/agent/max_turns.go", Symbol: "DefaultMaxTurns", Expr: "100", Face: "无面", Note: "主循环回合上限"},
	{Name: "maxturns.SubAgentMaxTurns", File: "core/internal/agent/max_turns.go", Symbol: "SubAgentMaxTurns", Expr: "DefaultMaxTurns / 5", Face: "无面", Note: "子代理回合上限（= DefaultMaxTurns/5）"},
	{Name: "memory.hotLimit", File: "core/internal/agent/memory.go", Symbol: "hotLimit", Expr: "4096", Face: "无面", Note: "热记忆上限（字节）"},
	{Name: "nettools.x3RewritePort", File: "core/internal/agent/net_tools.go", Symbol: "x3RewritePort", Expr: "9001", Face: "无面", Note: "X" + "3 直连改写端口"},
	{Name: "nettools.searchCacheTTL", File: "core/internal/agent/net_tools.go", Symbol: "searchCacheTTL", Expr: "5 * 60", Face: "无面", Note: "网络检索缓存 TTL（5*60 秒）"},
	// ── gateway 包（本批补齐：工具输出压缩 / DS4 路由 / 孵蛋等待 / 路由打分 / 输出预算 / 前缀缓存 / SSE 尾窗 / token 上限兜底） ──
	{Name: "compactor.toolOutputHeadLines", File: "core/internal/gateway/compactor.go", Symbol: "toolOutputHeadLines", Expr: "60", Face: "无面", Note: "工具输出保留开头行数"},
	{Name: "compactor.toolOutputTailLines", File: "core/internal/gateway/compactor.go", Symbol: "toolOutputTailLines", Expr: "40", Face: "无面", Note: "工具输出保留结尾行数"},
	{Name: "compactor.toolOutputMaxLen", File: "core/internal/gateway/compactor.go", Symbol: "toolOutputMaxLen", Expr: "800", Face: "无面", Note: "单个工具输出最大保留字符"},
	{Name: "ds4route.ds4MemGB", File: "core/internal/gateway/ds4_route.go", Symbol: "ds4MemGB", Expr: "86", Face: "无面", Note: "DS4 路由内存判据（GB）"},
	{Name: "eggwarmup.eggLoadTimeout", File: "core/internal/gateway/egg_warmup.go", Symbol: "eggLoadTimeout", Expr: "180 * time.Second", Face: "无面", Note: "孵蛋（预热）等待上限"},
	{Name: "eggwarmup.eggPeekLimit", File: "core/internal/gateway/egg_warmup.go", Symbol: "eggPeekLimit", Expr: "4 << 10", Face: "无面", Note: "预热认错只读字节数（4<<10）"},
	{Name: "ledgerroute.ledgerNoFitPenalty", File: "core/internal/gateway/ledger_route.go", Symbol: "ledgerNoFitPenalty", Expr: "-6", Face: "无面", Note: "路由打分：装不下罚分"},
	{Name: "ledgerroute.ledgerLoadingPenalty", File: "core/internal/gateway/ledger_route.go", Symbol: "ledgerLoadingPenalty", Expr: "-3", Face: "无面", Note: "路由打分：目标正在加载罚分"},
	{Name: "ledgerroute.ledgerColdPenalty", File: "core/internal/gateway/ledger_route.go", Symbol: "ledgerColdPenalty", Expr: "-2", Face: "无面", Note: "路由打分：目标未驻留（冷/温态）罚分"},
	{Name: "outbudget.bytesPerToken", File: "core/internal/gateway/outbudget.go", Symbol: "bytesPerToken", Expr: "4", Face: "无面", Note: "token↔字节 估算比"},
	{Name: "outbudget.defaultCtxWindow", File: "core/internal/gateway/outbudget.go", Symbol: "defaultCtxWindow", Expr: "32768", Face: "无面", Note: "卵未声明上下文时的保守默认"},
	{Name: "outbudget.minReserveTokens", File: "core/internal/gateway/outbudget.go", Symbol: "minReserveTokens", Expr: "2048", Face: "无面", Note: "安全余量下限"},
	{Name: "outbudget.maxOutCeiling", File: "core/internal/gateway/outbudget.go", Symbol: "maxOutCeiling", Expr: "32768", Face: "无面", Note: "单次输出上限"},
	{Name: "outbudget.minOutTokens", File: "core/internal/gateway/outbudget.go", Symbol: "minOutTokens", Expr: "1024", Face: "无面", Note: "最小输出额度"},
	{Name: "prefixcache.defaultPrefixWindowN", File: "core/internal/gateway/prefix_cache.go", Symbol: "defaultPrefixWindowN", Expr: "50", Face: "无面", Note: "前缀缓存滑动窗口样本数"},
	{Name: "prefixcache.defaultPrefixWindowDur", File: "core/internal/gateway/prefix_cache.go", Symbol: "defaultPrefixWindowDur", Expr: "10 * time.Minute", Face: "无面", Note: "前缀缓存滑动窗口时长"},
	{Name: "prefixcache.defaultPrefixMinAlertSamples", File: "core/internal/gateway/prefix_cache.go", Symbol: "defaultPrefixMinAlertSamples", Expr: "3", Face: "无面", Note: "前缀告警最小样本数"},
	{Name: "prefixcache.prefixAlertAbsDrop", File: "core/internal/gateway/prefix_cache.go", Symbol: "prefixAlertAbsDrop", Expr: "0.30", Face: "无面", Note: "前缀命中率绝对跌幅告警阈值"},
	{Name: "prefixcache.prefixAlertRelFactor", File: "core/internal/gateway/prefix_cache.go", Symbol: "prefixAlertRelFactor", Expr: "0.60", Face: "无面", Note: "前缀命中率相对因子告警阈值"},
	{Name: "prefixcache.maxPrefixAlerts", File: "core/internal/gateway/prefix_cache.go", Symbol: "maxPrefixAlerts", Expr: "100", Face: "无面", Note: "前缀告警保留上限"},
	{Name: "prefixcache.maxPrefixModels", File: "core/internal/gateway/prefix_cache.go", Symbol: "maxPrefixModels", Expr: "64", Face: "无面", Note: "跟踪的前缀模型数上限"},
	{Name: "prefixcache.defaultFlushEvery", File: "core/internal/gateway/prefix_cache.go", Symbol: "defaultFlushEvery", Expr: "5 * time.Second", Face: "无面", Note: "前缀缓存落盘间隔"},
	{Name: "prefixcache.defaultFlushSamples", File: "core/internal/gateway/prefix_cache.go", Symbol: "defaultFlushSamples", Expr: "10", Face: "无面", Note: "落盘前最小样本数"},
	{Name: "prefixcache.maxUnknownLastKeys", File: "core/internal/gateway/prefix_cache.go", Symbol: "maxUnknownLastKeys", Expr: "24", Face: "无面", Note: "未知 last-key 保留上限"},
	{Name: "prefixcache.maxUnknownShapes", File: "core/internal/gateway/prefix_cache.go", Symbol: "maxUnknownShapes", Expr: "16", Face: "无面", Note: "未知形态保留上限"},
	{Name: "ssestee.sseTeeLimit", File: "core/internal/gateway/sse_usage_tee.go", Symbol: "sseTeeLimit", Expr: "16 << 10", Face: "无面", Note: "SSE 尾窗字节数（16<<10）"},
	{Name: "tokencap.maxTokensCapDefault", File: "core/internal/gateway/tokencap.go", Symbol: "maxTokensCapDefault", Expr: "maxOutCeiling", Face: "无面", Note: "token 上限兜底默认（= maxOutCeiling）"},
	// ── gateway 包（2026-10-18 补齐：输出预算 fail-closed 那一批，tokencap.go 144-180） ──
	{Name: "tokencap.OutbudgetFailModeEnv", File: "core/internal/gateway/tokencap.go", Symbol: "OutbudgetFailModeEnv", Expr: "\"ZERG_OUTBUDGET_FAIL_MODE\"", Face: "只读面", Note: "fail-closed 开关的环境变量名（每次裁决现读，改即生效，不必重编）"},
	{Name: "tokencap.outbudgetFailModeClosed", File: "core/internal/gateway/tokencap.go", Symbol: "outbudgetFailModeClosed", Expr: "\"closed\"", Face: "无面", Note: "开关字面 closed：默认档，判不了即按拒发（fail-closed）"},
	{Name: "tokencap.outbudgetFailModeOpen", File: "core/internal/gateway/tokencap.go", Symbol: "outbudgetFailModeOpen", Expr: "\"open\"", Face: "无面", Note: "开关字面 open：唯恰等于它才回到旧档（放行 + 一行日志）"},
	{Name: "tokencap.outBudgetMinAvail", File: "core/internal/gateway/tokencap.go", Symbol: "outBudgetMinAvail", Expr: "512", Face: "无面", Note: "剩余输出空间硬下限（< 它 ⇒ 拒发；故意低于 minOutTokens 1024）"},
	{Name: "tokencap.outBudgetRejectCodeOverCtx", File: "core/internal/gateway/tokencap.go", Symbol: "outBudgetRejectCodeOverCtx", Expr: "\"output_budget_prompt_over_ctx\"", Face: "无面", Note: "拒发错误码：提示已超上下文（经 TransformError 回给调用方）"},
	{Name: "tokencap.outBudgetRejectCodeRemainder", File: "core/internal/gateway/tokencap.go", Symbol: "outBudgetRejectCodeRemainder", Expr: "\"output_budget_remainder_below_min\"", Face: "无面", Note: "拒发错误码：剩余输出额度不足"},
	{Name: "gateway.routeAutoLoadEnv", File: "core/internal/gateway/egg_warmup.go", Symbol: "routeAutoLoadEnv", Expr: "\"ZERG_ROUTE_AUTOLOAD\"", Face: "无面", Note: "路由 pin 的目标机上卵是冷时按需孵一次（缺省开；off/0/false/no 关）"},
	// ── 2026-11-23 新增三枚（压缩预算 / 冷启等待 / 任务黏机租约）──
	{Name: "gateway.routeAutoLoadWaitEnv", File: "core/internal/gateway/egg_warmup.go", Symbol: "routeAutoLoadWaitEnv", Expr: "\"ZERG_ROUTE_AUTOLOAD_WAIT_S\"", Face: "无面", Note: "冷启后等 ready 的上限（秒；缺省 600，夹 60–3600）"},
	{Name: "gateway.dispatchLeaseEnv", File: "core/internal/gateway/gateway.go", Symbol: "dispatchLeaseEnv", Expr: "\"ZERG_ROUTE_DISPATCH_LEASE_S\"", Face: "无面", Note: "派发后视为「忙」的窗口（秒；缺省 90，夹 5–900）——子端心跳滞后期间挡同刻并发"},
	{Name: "api.EnvTaskCompactBudget", File: "core/internal/api/chat_task_budget.go", Symbol: "EnvTaskCompactBudget", Expr: "\"ZERG_CHAT_COMPACT_BUDGET\"", Face: "无面", Note: "任务路径压缩预算显式覆盖（正整数 token；缺省=可用窗口一半）"},
	{Name: "api.EnvChatMachineLease", File: "core/internal/api/master_scheduler.go", Symbol: "EnvChatMachineLease", Expr: "\"ZERG_CHAT_MACHINE_LEASE_S\"", Face: "无面", Note: "任务→机器短时租约时长（秒；缺省 1200，夹 60–7200）"},
}

// Knobs — 回读旋钮表（导出 · 供命令/文档面消费）。
func Knobs() []Knob { return append([]Knob(nil), knobs...) }
