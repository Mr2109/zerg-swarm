package main

import "fmt"

// chat_autoresume.go —— `zerg chat send --resume` 撞墙钟后**自动续跑**的小工具（★ 纯函数 · 不接线）。
//
// ★ 本件只放两个纯函数（✗ 不碰 family_chat.go —— 接线留给下一片）：
//
//	· `resumeArgsOnce` —— 拼「续跑一次」的 CLI 参数（host 由调用方另外拼）；
//	· `resumeBanner` —— 撞墙钟（exit 11）时才冒一行「自动续跑」提示。
//
// ★ 两条都不读盘、不打日志、不碰全局状态 —— 纯函数，只靠参数。

// resumeArgsOnce —— 拼「自动续跑一次」的 CLI 参数。
//
// ★ 简化版：只返回 {"chat","send","--session",sid,"--resume","--timeout",timeout}，
// host 由调用方另外拼（本件不碰 --host）。
func resumeArgsOnce(sid string, timeout string) []string {
	return []string{"chat", "send", "--session", sid, "--resume", "--timeout", timeout}
}

// resumeBanner —— 撞墙钟（exit 11）时才冒一行「自动续跑」提示，否则空串。
//
// rc==exitTimeout 时返回一行【自动续跑】…（含会话 id），否则返回空串。
func resumeBanner(rc int, sid string) string {
	if !autoResumeEligible(rc, false) {
		return ""
	}
	return fmt.Sprintf("【自动续跑】会话 %s 撞墙钟超时结束（exit %d）—— 自动续跑一次\n", sid, rc)
}

// autoResumeEligible —— 撞墙钟(=exitTimeout 11) 且本次没带 --resume ⇒ 可自动续跑一次。
func autoResumeEligible(rc int, hasResume bool) bool { return rc == exitTimeout && !hasResume }
