package chat

// redact.go — #07：摘要等文本**入库前**抹掉高置信凭据形态（压缩·07）。
//
// 为什么必须有这一层：摘要正文由模型写，输入是工具输出 —— 一条 `cat .env`、一次
// `curl -H "Authorization: Bearer ***"` 就会把真令牌带进摘要，而摘要是要落 chat.db 的。
// 违反「凭据五不进」（不进库/不进日志/不进聊天）。这里做**打码**而不是整段丢弃：
// 保留上下文语义，只抹掉凭据本身。
//
// ★ 2026-11-05（压缩·07 补）：策略本体已上收到零依赖叶包 `obs/redact`
// （`RedactSummaryText`）。原因有两条：
//
//	① loopcore 也要同一份规则，而 loopcore 不能 import chat（测试环）⇒ 过去在
//	   loopcore/redact_summary.go 抄了一份，靠「人工同源」维持 —— 那是下一次漂移的种子；
//	② 四类形态（令牌 / 家目录 / 内网地址 / 邮箱）与一组**反例**（sha256、版本号、
//	   普通路径）必须一处判，两处各判必然一边宽一边窄（D18：策略不一致）。
//
// 本文件只留 chat 的入口名（调用点与既有用例不动语义），规则一个字都不在这里写。
// 占位符口径：`<REDACTED:kind>`（kind ∈ token/home/internal_ip/email）—— 只换不删。

import "github.com/Mr2109/zerg-swarm/core/internal/obs/redact"

// RedactSecrets — 返回脱敏后的文本与命中处数（0 = 原样返回，不复制）。
//
// 口径见 obs/redact.RedactSummaryText：`ghp_…` / `sk-…` / Bearer / X-Auth-Token /
// 凭据键名后的长 hex·base64 一律替成 `<REDACTED:token>`；家目录前缀、内网地址（含端口）、
// 邮箱同理。**裸的 sha1/sha256/md5 摘要、版本号、普通路径不遮**（反例在 obs/redact 的用例里）。
//
// ✗ 本函数不打日志：命中值不许进日志（调用方只许记 kind 名与次数）。
func RedactSecrets(s string) (string, int) {
	out, hits := redact.RedactSummaryText(s)
	return out, redact.SummaryHitTotal(hits)
}
