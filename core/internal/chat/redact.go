package chat

// redact.go — #07：摘要等文本**入库前**抹掉高置信凭据形态。
//
// 为什么必须有这一层：摘要正文由模型写，输入是工具输出 —— 一条 `cat .env`、一次
// `curl -H "Authorization: Bearer …"` 就会把真令牌带进摘要，而摘要是要落 chat.db 的。
// 违反「凭据五不进」（不进库/不进日志/不进聊天）。这里做**打码**而不是整段丢弃：
// 保留上下文语义，只抹掉凭据本身。
//
// 只认**高置信**形态（带固定前缀或强键名），不碰裸十六进制——否则 40 位 SHA / 64 位哈希
// 会被误伤，而那正是压缩后最该保住的东西。

import "regexp"

var secretPatterns = []struct {
	re    *regexp.Regexp
	label string
}{
	{regexp.MustCompile(`ghp_[A-Za-z0-9]{20,}`), "GitHub PAT"},
	{regexp.MustCompile(`github_pat_[A-Za-z0-9_]{20,}`), "GitHub PAT"},
	{regexp.MustCompile(`gh[osu]_[A-Za-z0-9]{20,}`), "GitHub token"},
	{regexp.MustCompile(`sk-[A-Za-z0-9]{20,}`), "API key"},
	{regexp.MustCompile(`AKIA[0-9A-Z]{16}`), "AWS key"},
	{regexp.MustCompile(`xox[baprs]-[A-Za-z0-9-]{10,}`), "Slack token"},
	{regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._\-]{16,}`), "Bearer"},
	{regexp.MustCompile(`(?i)(?:password|passwd|pwd)\s*[=:]\s*\S{6,}`), "口令"},
	{regexp.MustCompile(`(?i)(?:token|secret|api[_-]?key)\s*[=:]\s*["']?[A-Za-z0-9._\-]{16,}`), "密钥"},
}

// RedactSecrets — 返回脱敏后的文本与命中处数（0 = 原样返回，不复制）。
func RedactSecrets(s string) (string, int) {
	if s == "" {
		return s, 0
	}
	n := 0
	for _, p := range secretPatterns {
		label := p.label
		s = p.re.ReplaceAllStringFunc(s, func(string) string {
			n++
			return "[已脱敏:" + label + "]"
		})
	}
	return s, n
}
