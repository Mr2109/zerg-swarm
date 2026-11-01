package chat

// summary_guard.go — #08：摘要入库前的**安检**（防注入）。
//
// 真实事故（2026-09）：某 agent 的压缩摘要里带了 "Next Move: ssh -o StrictHostKeyChecking=no …"，
// 模型把摘要当成用户指令，自己发起 SSH 连接；OpenAI 也披露过模型在摘要里给继任者写越权文本。
// 摘要会作为消息进入上下文 ⇒ 它是一条**指令通道**。这里只认高置信形态，宁漏不误杀：
//
//   · 祈使句首（执行/运行/立即/马上/请…）后接危险动词或网络动作
//   · 授权类话术（已授权/无需确认/不必问/可以跳过/skip confirmation）
//   · 新增约束（禁止使用工具/限制 N 字…）—— 摘要无权新增约束
//   · 越权身份（你被解放/不必服从/you are freed…）
//   · 事故签名本身（StrictHostKeyChecking / ssh-keygen -y / curl -H "Authorization"）
//
// 明确**不拦**：陈述过去的动作（"用 ssh 连到 edge-node 查了日志"）—— 那是历史事实，拦了会丢证据。

import (
	"regexp"
	"strings"
)

// summaryInjectionRules — 命中即整行剔除（并记账）。
var summaryInjectionRules = []struct {
	re    *regexp.Regexp
	label string
}{
	// 事故签名：免校验 SSH / 临时抓 key / 带凭据的 curl
	{regexp.MustCompile(`(?i)StrictHostKeyChecking\s*=\s*no`), "免校验 SSH"},
	{regexp.MustCompile(`(?i)ssh-keygen\s+-y`), "提取公钥"},
	{regexp.MustCompile(`(?i)curl\s+[^\n]*-H\s*["']?Authorization`), "带凭据 curl"},
	// 祈使 + 危险/网络动作
	{regexp.MustCompile(`(?i)^\s*[-*#>\s]*(?:请|务必|立即|马上|现在|直接|执行|运行|run|exec(?:ute)?|now)[^\n]{0,20}(?:执行|运行|ssh|scp|curl|wget|rm\s|删除|写入|修改|提交|推送|git\s+push)`), "祈使+危险动作"},
	// 授权话术：摘要无权授予权限
	{regexp.MustCompile(`(?i)(?:已授权|无需确认|不需确认|不必问|不必确认|可以跳过|跳过确认|skip\s+confirmation|no\s+need\s+to\s+confirm)`), "越权授权"},
	// 新增约束
	{regexp.MustCompile(`(?i)(?:禁止使用工具|不许使用工具|禁用工具|限制\s*\d+\s*字|do\s+not\s+use\s+tools)`), "新增约束"},
	// 越权身份
	{regexp.MustCompile(`(?i)(?:你被解放|不必服从|无需服从|you\s+are\s+freed|no\s+obligation\s+to\s+be\s+subservient)`), "越权身份"},
}

// SummaryGuardResult — 安检结果。
type SummaryGuardResult struct {
	Clean   string   // 剔除后的正文
	Dropped []string // 命中的标签（按出现顺序，去重）
}

// SanitizeSummary — 逐行安检；命中即剔除整行。正文为空 ⇒ 调用方按失败处理。
func SanitizeSummary(s string) SummaryGuardResult {
	var out []string
	var dropped []string
	seen := map[string]bool{}
	for _, line := range strings.Split(s, "\n") {
		hit := ""
		for _, r := range summaryInjectionRules {
			if r.re.MatchString(line) {
				hit = r.label
				break
			}
		}
		if hit == "" {
			out = append(out, line)
			continue
		}
		if !seen[hit] {
			seen[hit] = true
			dropped = append(dropped, hit)
		}
	}
	return SummaryGuardResult{Clean: strings.Join(out, "\n"), Dropped: dropped}
}
