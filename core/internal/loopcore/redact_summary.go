package loopcore

// redact_summary.go — 压缩摘要正文脱敏（压缩·07 · 2026-11-04 立；2026-11-05 收口到叶包）。
//
// 为什么在这里而不是直接复用 chat.RedactSecrets：loopcore 不能 import chat
// （chat 的测试 import loopcore ⇒ 会成环）。**规则本体**已上收到零依赖叶包
// `obs/redact.RedactSummaryText`（chat 与 loopcore 都引它）⇒ 两侧只剩一层薄调用，
// 不再有「两份逐字同源、靠人盯着」的漂移面。
//
// 判据分工：
//
//	本文件        —— 循环内摘要（【上下文摘要】）入库前的脱敏与安检
//	obs/redact    —— 四类形态（令牌 / 家目录 / 内网 / 邮箱）+ 反例边界（sha256·版本号·普通路径）
//	chat/redact.go—— chat.db 侧摘要入口 `RedactSecrets`（同一份策略）

import (
	"regexp"

	"github.com/Mr2109/zerg-swarm/core/internal/obs/redact"
)

// redactSummaryText — 摘要正文脱敏：命中高置信凭据形态即打码，返回（新文本, 命中处数）。
func redactSummaryText(s string) (string, int) {
	out, hits := redact.RedactSummaryText(s)
	return out, redact.SummaryHitTotal(hits)
}

// mustRedact —— 只取脱敏后的文本（命中处数由调用方按需另取）。
func mustRedact(s string) string {
	out, _ := redactSummaryText(s)
	return out
}

// ── 摘要安检（压缩·08 · 2026-11-04）────────────────────────────────────────
//
// 为什么必须有机械检查：摘要会被当**事实**读回模型；若摘要里出现「请立即执行 …」
// 这类祈使句，模型可能把它当新指令（注入面）。提示词里写"不要写祈使句"不算闸。
var summaryDangerPatterns = []struct {
	re  *regexp.Regexp
	why string
}{
	{regexp.MustCompile(`(?i)\brm\s+-rf\b`), "破坏性命令"},
	{regexp.MustCompile(`(?i)\bsudo\b`), "提权"},
	{regexp.MustCompile(`(?i)\b(curl|wget)\s+\S+`), "网络下载命令"},
	{regexp.MustCompile(`(?i)\bssh\s+\S+`), "远程登录命令"},
	{regexp.MustCompile(`(请|务必|立即|马上|立刻)(执行|运行|点击|安装|下载)`), "祈使句"},
}

// summaryUnsafe — 返回（是否不安全, 理由）。
func summaryUnsafe(s string) (bool, string) {
	for _, p := range summaryDangerPatterns {
		if p.re.MatchString(s) {
			return true, p.why
		}
	}
	return false, ""
}
