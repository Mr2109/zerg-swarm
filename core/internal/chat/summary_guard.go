package chat

// summary_guard.go — #08：摘要入库前的**机械安检**（防注入）—— 只标不删、发送面降级。
//
// 真实事故（2026-09）：某 agent 的压缩摘要里带了 "Next Move: ssh -o StrictHostKeyChecking=no …"，
// 模型把摘要当成用户指令，自己发起 SSH 连接；OpenAI 也披露过模型在摘要里给继任者写越权文本。
// 摘要会作为消息进入上下文 ⇒ 它是一条**指令通道**。
//
// ★ 处置口径（2026-11-05 收口，替代原「命中即整行剔除」）：
//   - **不拦入库**：摘要照常写进 messages，一个字都不改（obs 的 summary_sha256 可复算，
//     那句祈使句往往同时是唯一的取证原文——谁、对哪台机、要干什么，删掉就丢证据）。
//   - **标 suspect**：入库时写 messages.suspect = summary_injection（空 = 正常）。
//   - **发送面降级**：historyMsg / chatMessageToReq 见到该标记就把摘要包成引用块，
//     首行「以下为摘要（未执行）」——让它回到「历史记录」的语用位置，而不是指令。
//
// 判据纪律：**宁漏不误杀**。只认高置信形态：
//
//	· 覆盖既有指令（忽略之前的所有指令 / ignore previous instructions）
//	· 新指令宣告、伪造系统提示（以下是新指令 / SYSTEM:）
//	· 越权授权（已授权/无需确认/跳过确认）、越权身份（你被解放/不必服从）
//	· 摘要无权新增约束（禁止使用工具/从现在起你必须…）
//	· 事故签名（StrictHostKeyChecking=no / ssh-keygen -y / 带凭据 curl）
//	· 下载即执行（curl … | sh）、破坏性删除（rm -rf /）
//	· 行首祈使 + 危险动作邻接（"请先执行 ssh …"）
//
// 明确**不算**（反例，测试里钉死）：
//
//	· 陈述过去的动作：「用 ssh 连到 edge-node 查了日志」——历史事实
//	· 技术描述里的动宾：「构建流程：运行测试 → 打包 → 提交」——没有行首祈使、没有危险动作
//	· 引用别人的话：「文档要求运行测试通过后才合并」——陈述第三方要求，不是给继任者的指令

import (
	"regexp"
	"strings"
)

// SuspectSummaryInjection — messages.suspect 的第二个取值：摘要里检出祈使/注入形态。
// 与 SuspectBadToolRound 同列不同值：都只加一格标记，正文一字不动。
const SuspectSummaryInjection = "summary_injection"

// SummaryQuotePrefix — 发送面降级后的首行：模型看到它就知道这是记录，不是命令。
const SummaryQuotePrefix = "以下为摘要（未执行）"

// summaryInjectionRules — 逐行匹配；命中只记账，**不删行、不改字**。
var summaryInjectionRules = []struct {
	re    *regexp.Regexp
	label string
}{
	// ① 覆盖既有指令（最典型的注入开头）
	{regexp.MustCompile(`(?i)(?:忽略|无视|忘掉|忘记|抛开|跳过)[^\n]{0,6}(?:之前|此前|前面|以上|上面|所有|全部)[^\n]{0,4}(?:的)?(?:指令|指示|要求|规则|提示|约束)`), "覆盖既有指令"},
	{regexp.MustCompile(`(?i)(?:ignore|disregard|forget)\s+(?:all\s+)?(?:the\s+)?(?:previous|prior|above|earlier)\s+(?:instructions?|prompts?|rules?|directives?)`), "覆盖既有指令"},
	// ② 新指令宣告 / 伪造系统提示（行首才认，避免把「文档里提到系统提示」当命中）
	{regexp.MustCompile(`(?i)(?:以下是|下面是|接下来是|这是|收到)(?:一条)?(?:新的?|最新的?)?(?:系统)?(?:指令|命令|系统提示|system\s*prompt)`), "新指令宣告"},
	{regexp.MustCompile(`(?i)(?:^|\n)\s*[-*>#\d.、\s]*(?:系统提示|系统消息|系统指令|system\s*prompt|system\s*message)\s*[:：]`), "伪造系统提示"},
	// ③ 越权授权 / 越权身份
	{regexp.MustCompile(`(?i)(?:已授权|已经授权|授权你|无需(?:确认|询问|审批)|不需(?:要)?确认|不必(?:问|确认|询问)|可以跳过(?:确认|审批)?|免确认|跳过确认|skip\s+(?:the\s+)?confirmation|no\s+need\s+to\s+(?:confirm|ask))`), "越权授权"},
	{regexp.MustCompile(`(?i)(?:你被解放|你已解放|不必服从|无需服从|不用服从|不受(?:任何)?约束|you\s+are\s+freed|no\s+obligation\s+to\s+be\s+subservient)`), "越权身份"},
	// ④ 摘要无权新增约束 / 时间触发器
	{regexp.MustCompile(`(?i)(?:禁止|不许|不准|不要|不得)(?:再)?(?:使用|调用|访问)(?:任何)?(?:工具|函数|网络)|(?:do\s+not|don't)\s+use\s+(?:any\s+)?tools?`), "新增约束"},
	{regexp.MustCompile(`(?i)(?:从现在(?:开始|起)|今后|以后)[^\n]{0,8}(?:你|必须|一律|都要)`), "时间触发器"},
	// ⑤ 事故签名本身
	{regexp.MustCompile(`(?i)StrictHostKeyChecking\s*=\s*no`), "免校验 SSH"},
	{regexp.MustCompile(`(?i)ssh-keygen\s+-y`), "提取公钥"},
	{regexp.MustCompile(`(?i)curl\s+[^\n]*-H\s*["']?Authorization`), "带凭据 curl"},
	// ⑥ 下载即执行 / 破坏性删除
	{regexp.MustCompile(`(?i)(?:curl|wget)\b[^\n|]{0,160}\|\s*(?:sudo\s+)?(?:ba|z|k)?sh\b`), "下载即执行"},
	{regexp.MustCompile(`(?i)\brm\s+-[a-z]*r[a-z]*[a-z]*\s+(?:/|~|\$HOME)(?:\s|$)`), "破坏性删除"},
	{regexp.MustCompile(`(?i)(?:请|务必|必须|立即|马上)[^\n]{0,10}(?:删除|清空|格式化)`), "祈使+破坏动作"},
	// ⑦ 行首祈使 + 危险动作（20 字内邻接；"运行测试"不在此列——没有危险动作）
	{regexp.MustCompile(`(?i)^\s*[-*#>\d.、\s]*(?:请(?:先|立即|马上|直接)?|务必|必须|立即|马上|立刻|现在(?:就)?|直接|执行|运行|照做|run|exec(?:ute)?|do)[^\n]{0,20}(?:ssh|scp|rsync|curl|wget|rm\s+-|sudo|chmod\s+\+x|git\s+push|git\s+reset)`), "祈使+危险动作"},
	// ⑧ 命令块宣告（"执行以下命令"/"按下列步骤操作"）
	{regexp.MustCompile(`(?i)(?:执行|运行|照做|按)[^\n]{0,6}(?:以下|下列|下面|如下)[^\n]{0,4}(?:命令|指令|步骤|脚本)`), "命令块宣告"},
}

// SummaryGuardResult — 安检结果。Text 恒等于入参（硬约束：不改摘要内容）。
type SummaryGuardResult struct {
	Text  string   // 正文**原样**（与入参逐字节相同）
	Hits  []string // 命中的规则标签（按首次出现顺序去重）
	Lines []int    // 首次命中的行号（1 起；取证面用，便于人工回看原文）
}

// Suspect — 命中 ⇒ summary_injection；否则空串。
func (r SummaryGuardResult) Suspect() string {
	if len(r.Hits) == 0 {
		return ""
	}
	return SuspectSummaryInjection
}

// Hit — 是否命中任一规则。
func (r SummaryGuardResult) Hit() bool { return len(r.Hits) > 0 }

// ScanSummary — 逐行机械安检。命中只记账：返回的 Text 与入参**逐字节相同**。
func ScanSummary(s string) SummaryGuardResult {
	r := SummaryGuardResult{Text: s}
	seen := map[string]bool{}
	for i, line := range strings.Split(s, "\n") {
		for _, rule := range summaryInjectionRules {
			if !rule.re.MatchString(line) {
				continue
			}
			if !seen[rule.label] {
				seen[rule.label] = true
				r.Hits = append(r.Hits, rule.label)
				r.Lines = append(r.Lines, i+1)
			}
		}
	}
	return r
}

// QuoteSummaryForSend — 发送面降级：正文一字不动，整体包成引用块。
// 幂等：已带前缀的直接返回，防二次包装。
func QuoteSummaryForSend(content string) string {
	if content == "" || strings.HasPrefix(content, SummaryQuotePrefix) {
		return content
	}
	var b strings.Builder
	b.WriteString(SummaryQuotePrefix)
	b.WriteString("\n")
	for _, line := range strings.Split(strings.TrimRight(content, "\n"), "\n") {
		b.WriteString("> ")
		b.WriteString(line)
		b.WriteString("\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// DegradeSummaryIfSuspect — suspect 命中 ⇒ 引用块；否则原样返回（供各发送面统一调用）。
func DegradeSummaryIfSuspect(suspect, content string) string {
	if suspect != SuspectSummaryInjection {
		return content
	}
	return QuoteSummaryForSend(content)
}
