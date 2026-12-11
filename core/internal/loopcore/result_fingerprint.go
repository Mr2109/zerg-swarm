package loopcore

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

// ★ 2026-12-10（Mr2109 开工 · 设计稿 v0.4 · D2/A3d）：
// 结果指纹 —— 判断「这一轮到底有没有拿到新东西」。
//
// 病（实测）：族级空转计数器 `familyIdle` 只在**写盘**时清零 ⇒ 只读勘察（`code show` / `code find`
// 每轮换参数、每轮拿到新读数）被判「零进展」⇒ 收尾退 9。R2B 那路 20 次调用参数全不同，照样判空转。
//
// 治法：进展信号改成「结果**内容**是否变化」。但工具结果里天然带时间戳 / 签名 / 每次不同的 id，
// 若直接哈希全文，指纹**每轮必变** ⇒ 判据永不触发（比现状更弱，一评 S1 抓到的正是这个）。
// 所以先**剔除非确定性段**再哈希；剔除规则不稳时调用方应退回纯参数键。
var (
	// [SIG] 行：本仓工具回执带的签名行（每次不同，与内容无关）
	// ★ 2026-12-10（VP1 审计抓到的**致命漏洞**，已修）：本仓工具回执的取证头是
	//   `[EXEC x-<8hex>]` 与 `[SIG …]`（见 `core/cmd/zerg/family_chat_verify.go:5`），
	//   而原正则只认「`[SIG]` 无空格」形态 ⇒ 两种真实形态全漏 ⇒ EXEC 的随机 id 进哈希
	//   ⇒ 指纹每轮必变 ⇒ 空转判据永不触发（比修前更弱）。这里三种形态一起兜。
	rfSigLine = regexp.MustCompile(`(?m)^\s*\[(?:SIG|EXEC)\b[^\]]*\].*$`)
	// exec_id / signed_at / 各类 id 与时刻字段
	rfExecID   = regexp.MustCompile(`(?i)"?exec_id"?\s*[:=]\s*"?[0-9a-zA-Z_-]+"?`)
	rfSignedAt = regexp.MustCompile(`(?i)"?signed_at"?\s*[:=]\s*"?[0-9TZ:.+\-]+"?`)
	rfRFC3339  = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})\b`)
	// 耗时：120ms / 1.53s / 200 µs
	rfDuration = regexp.MustCompile(`\b\d+(?:\.\d+)?\s*(?:ns|µs|us|ms|s)\b`)
	// 进程号
	rfPID = regexp.MustCompile(`(?i)\bpid\s*[:=]?\s*\d+\b`)
	// uuid
	rfUUID = regexp.MustCompile(`\b[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\b`)
)

// ResultFingerprint —— 工具名 + 规范化参数 + 剔除噪声后的结果正文，取 sha256 前 16 位十六进制。
//
// 刻意**短**（16 位）够用且日志可读；碰撞在「同轮内比较」这一用途上不影响判断。
func ResultFingerprint(tool, args, result string) string {
	h := sha256.New()
	h.Write([]byte(tool))
	h.Write([]byte{0})
	h.Write([]byte(NormalizeForFingerprint(args)))
	h.Write([]byte{0})
	h.Write([]byte(NormalizeForFingerprint(result)))
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// NormalizeForFingerprint —— 剔除非确定性段并压平空白。导出是给单测与排障用。
func NormalizeForFingerprint(s string) string {
	s = rfSigLine.ReplaceAllString(s, "")
	s = rfExecID.ReplaceAllString(s, "")
	s = rfSignedAt.ReplaceAllString(s, "")
	s = rfRFC3339.ReplaceAllString(s, "<TS>")
	s = rfUUID.ReplaceAllString(s, "<UUID>")
	s = rfPID.ReplaceAllString(s, "<PID>")
	s = rfDuration.ReplaceAllString(s, "<DUR>")
	s = strings.TrimSpace(s)
	return strings.Join(strings.Fields(s), " ")
}
