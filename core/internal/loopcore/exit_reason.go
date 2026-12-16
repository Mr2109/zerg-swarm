package loopcore

// exit_reason.go —— 结束原因的**分类学**（Mr2109 2026-11-12 拍板）。
//
// 病：ExitKind 只有一个词、且只进观测面 ⇒ 模型看不到真因，只能猜。
// 实测：会话 `chat_20261112_002407_bf6e55` 里「收回」出现 0 次（系统根本没说话），
// 模型却写下「因系统按正文闸收回工具而中断」——**自己编的**。
//
// 本件给三种「原来没有名字」的结束面正名，并把一个枚举值扩成一行可读的理由：
//
//	【结束原因】kind=budget_exhausted · 依据=tokens 262144/262144 · 责任面=系统（额度）
//	           · 建议=提高输出预算或把任务拆小
//
// 三格口径：**责任面**分「模型 / 系统 / 环境」——三类处置完全不同，混成一个 no_conclusion 等于没判。

const (
	// ExitBudgetExhausted —— 输出额度被耗尽（finish_reason=length / 截断）。
	// 与「模型想不出」必须分开：前者加预算或拆任务就能好，后者要换模型或改提示。
	ExitBudgetExhausted = "budget_exhausted"
	// ExitEnvFailed —— 环境坏了：引擎起不来、卷不可读、权限被拒。
	// 这类**不是**模型的错，报出来才知道该去修环境，而不是继续重试。
	ExitEnvFailed = "env_failed"
	// ExitCapabilityWithheld —— 系统主动收走了能力（撤工具 / 硬禁工具）。
	ExitCapabilityWithheld = "capability_withheld"
)

// exitBlame 返回 (责任面, 建议)。
func exitBlame(kind string) (string, string) {
	switch kind {
	case ExitBudgetExhausted:
		return "系统（额度）", "提高输出预算（按模型 ctx 派生）或把任务拆小"
	case ExitEnvFailed:
		return "环境", "先修环境（引擎/卷/权限），重试不会自愈"
	case ExitCapabilityWithheld:
		return "系统（能力面）", "看撤能力的判据是否误判（有进展不该撤）"
	case "max_rounds":
		return "系统（轮次预算）", "拆小任务或提高轮次预算"
	case "no_progress":
		return "模型（原地打转）", "换做法或拆步；同工具同参数重复不算进展"
	case "loopguard_escalate":
		return "模型（死循环）", "同上；另需补一次「只说结论」的终答"
	case "wall_clock", "round_timeout", "upstream_timeout":
		return "环境（耗时）", "看单轮时长：模型慢/引擎排队，必要时降上下文或换机器"
	case "bad_format", "empty_args":
		return "模型（格式）", "看工具描述与示例；同一格式错反复出现要改提示面"
	case "natural":
		return "—", "正常收口"
	}
	return "未判", "补这一类的责任面与建议（✗ 留空）"
}

// ExitReasonLine —— 一行可读的结束原因（同时用于会话面与观测面）。
// evidence 形如 "tokens 262144/262144"、"idle 6/6"、"round 40/40"；空则写「未给」。
func ExitReasonLine(kind, evidence string) string {
	if kind == "" {
		kind = "未判"
	}
	if evidence == "" {
		evidence = "未给"
	}
	blame, advice := exitBlame(kind)
	return "【结束原因】kind=" + kind + " · 依据=" + evidence + " · 责任面=" + blame + " · 建议=" + advice
}
