package api

// machine_breaker.go —— 每设备熔断（F-4 的一半：连续失败摘除 + 冷却后自动恢复）。
//
// 病（实测 2026-12-12）：pc01 一次 503 把任务打掉，调度器**下一单还会挑它**，
// 于是同一台坏机连续吃掉多条任务，每条都白跑一轮。探活（dispatch_probe.go）挡的是
// "当下就不 ready"的机，挡不住"探活看起来 ready、一接活就 503"这种。
//
// 治：按设备记失败账 —— 窗口内连续 N 次失败 ⇒ 摘除一段时间（冷却）；冷却到期自动放回。
//   • 只统计**归因于设备**的失败（超时 / 连接失败 / 5xx / 容器起不来）；任务自身逻辑失败不算
//   • 成功一次即清零（不惩罚偶发抖动）
//   • 摘除与放回都写日志，✗ 静默

import (
	"strings"
	"sync"
	"time"
)

type breakerState struct {
	fails     int       // 窗口内连续失败次数
	firstFail time.Time // 本轮第一次失败时间
	openUntil time.Time // 摘除截止（零值 = 未摘除）
	lastWhy   string
}

var (
	breakerMu sync.Mutex
	breaker   = map[string]*breakerState{}

	breakerThreshold = 2                // 连续失败几次摘除
	breakerWindow    = 10 * time.Minute // 统计窗口
	breakerCooldown  = 10 * time.Minute // 摘除时长
)

// deviceFailureReason —— 这次失败算不算"设备的锅"。
// 归因规则（保守）：只有连接/超时/5xx/引擎不可用才算；任务自己的判据不过、模型说废话都不算。
func deviceFailureReason(errText string) (string, bool) {
	s := strings.ToLower(errText)
	switch {
	case s == "":
		return "", false
	case strings.Contains(s, "503"), strings.Contains(s, "502"),
		strings.Contains(s, "500"), strings.Contains(s, "connection refused"),
		strings.Contains(s, "no such host"), strings.Contains(s, "i/o timeout"),
		strings.Contains(s, "context deadline exceeded"), strings.Contains(s, "dial tcp"),
		strings.Contains(s, "engine not ready"), strings.Contains(s, "backend not ready"):
		return strings.TrimSpace(firstNonEmptyLine(errText, 80)), true
	}
	return "", false
}

// breakerAllow —— 这台设备现在允许接活吗（摘除期内 ⇒ false + 原因）。
func breakerAllow(machine string) (bool, string) {
	if machine == "" {
		return true, ""
	}
	breakerMu.Lock()
	defer breakerMu.Unlock()
	st, ok := breaker[machine]
	if !ok || st == nil {
		return true, ""
	}
	if !st.openUntil.IsZero() && time.Now().Before(st.openUntil) {
		return false, "熔断中（" + st.lastWhy + " · 剩 " + time.Until(st.openUntil).Round(time.Second).String() + "）"
	}
	return true, ""
}

// breakerFail —— 记一次设备失败；到阈值 ⇒ 摘除并返回 true（调用方据此打日志）。
func breakerFail(machine, errText string) (opened bool, why string) {
	if machine == "" {
		return false, ""
	}
	why, isDevice := deviceFailureReason(errText)
	if !isDevice {
		return false, ""
	}
	now := time.Now()
	breakerMu.Lock()
	defer breakerMu.Unlock()
	st, ok := breaker[machine]
	if !ok || st == nil {
		st = &breakerState{}
		breaker[machine] = st
	}
	// 窗口外 ⇒ 重新开始数
	if st.fails == 0 || now.Sub(st.firstFail) > breakerWindow {
		st.fails = 0
		st.firstFail = now
	}
	st.fails++
	st.lastWhy = why
	if st.fails >= breakerThreshold && (st.openUntil.IsZero() || !now.Before(st.openUntil)) {
		st.openUntil = now.Add(breakerCooldown)
		return true, why
	}
	return false, why
}

// breakerOK —— 这台设备成功了 ⇒ 清零（不惩罚偶发抖动）。
func breakerOK(machine string) {
	if machine == "" {
		return
	}
	breakerMu.Lock()
	defer breakerMu.Unlock()
	if st, ok := breaker[machine]; ok && st != nil {
		st.fails = 0
		st.openUntil = time.Time{}
		st.lastWhy = ""
	}
}

// breakerSnapshot —— 给审计/日志用的一行快照（无锁外泄，拷贝值）。
func breakerSnapshot(machine string) string {
	breakerMu.Lock()
	defer breakerMu.Unlock()
	st, ok := breaker[machine]
	if !ok || st == nil || st.fails == 0 {
		return "ok"
	}
	if !st.openUntil.IsZero() && time.Now().Before(st.openUntil) {
		return "open(" + st.lastWhy + ")"
	}
	return "fails=" + itoaSmall(st.fails)
}

func firstNonEmptyLine(s string, max int) string {
	for _, line := range strings.Split(s, "\n") {
		if strings.TrimSpace(line) != "" {
			r := []rune(strings.TrimSpace(line))
			if len(r) > max {
				return string(r[:max]) + "…"
			}
			return string(r)
		}
	}
	return ""
}

func itoaSmall(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
