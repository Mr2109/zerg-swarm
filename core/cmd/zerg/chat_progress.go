package main

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// chatProgressSink —— `--progress` 的进度面（缺口 `GAP-20261026-02`）。
//
// ★ 它只做一件事：把**已经到达客户端**的 SSE 事件翻成一行人面文字写 stderr。
//
//	✗ 不发请求、✗ 不改 `chatTurn` 的归并、✗ 不碰落库 —— `--progress` 不给时
//	sink 为 nil，`line` 是空操作，旧输出逐字节一致。
//
// ★ 为什么非有它不可：`chat send` / `chat ask` 跑长任务时，墙钟到点由派发层
//
//	（`wallclock.go`）直接 `os.Exit(11)` —— 进程被杀那一刻 stdout 可能只有半截正文，
//	会话里只有一条未完成的 assistant 消息，人看不出「走到第几轮、最后一个工具是什么」。
//	进度行逐行写 stderr（`os.Stderr` 无用户态缓冲）⇒ 超时之后仍在终端上。
type chatProgressSink struct {
	w      io.Writer
	rounds int // 已见轮数（只有 `round` 事件才涨）
	tools  int // 本轮已开始的工具调用数
}

const (
	// chatProgressArgsMaxRunes —— 工具参数一行内最多显示多少字（超出截尾，✗ 不许一行刷屏）。
	chatProgressArgsMaxRunes = 80
)

// newChatProgressSink —— `enabled=false` 或 `w==nil` ⇒ nil（nil 接收者的 `line` 是空操作）。
func newChatProgressSink(enabled bool, w io.Writer) *chatProgressSink {
	if !enabled || w == nil {
		return nil
	}
	fmt.Fprintln(w, "⋯ --progress：进度逐行写 stderr（stdout 仍只有正文/包封 · 落库语义不动）")
	return &chatProgressSink{w: w}
}

// line —— 一条事件 ⇒ 至多一行进度（空串 = 本事件在 `--progress` 档不显）。
//
// 只认四类「可判事实」：轮次边界（`round`）、工具开始（`tool_start`）、工具完成（`tool`）、
// 服务端标了 `stalled` 的心跳（`hb`）。其余事件（含 `tool_ping`）由既有人面那一行负责。
func (p *chatProgressSink) line(evName string, o jsonObj) {
	if p == nil {
		return
	}
	var msg string
	switch evName {
	case "round":
		p.rounds++
		msg = fmt.Sprintf("⋯ 第 %s 轮开始（已过 %sms · 已吐 %s 字）",
			chatProgressCell(o["round"]), chatProgressCell(o["turn_ms"]), chatProgressCell(o["out_chars"]))
	case "tool_start":
		p.tools++
		msg = fmt.Sprintf("⋯ 工具 #%d %s 开始%s", p.tools,
			chatProgressName(o["name"]), chatProgressArgs(o["args"]))
	case "tool":
		msg = fmt.Sprintf("⋯ 工具 %s 完成（结果 %d 字节）",
			chatProgressName(o["name"]), len(cell(o["result"])))
	case "hb":
		// 心跳 5s 一发 —— 只在**判死**那一档出声（`stalled` = 服务端按 90s 无进展算），
		// 否则长任务每 5s 一行会把 stderr 淹掉。
		if chatTruthy(cell(o["stalled"])) {
			msg = fmt.Sprintf("⚠ 已 %sms 无进展（第 %s 轮 · 阶段 %s）",
				chatProgressCell(o["progress_age_ms"]), chatProgressCell(o["round"]), chatProgressCell(o["phase"]))
		}
	}
	if msg != "" {
		fmt.Fprintln(p.w, msg)
	}
}

// chatProgressCell —— 一格必填文本（取不到 ⇒ `?`，✗ 不留「第  轮」那种空档）。
func chatProgressCell(v any) string {
	if s := strings.TrimSpace(cell(v)); s != "" {
		return s
	}
	return "?"
}

// chatProgressName —— 工具名（取不到 ⇒ `?`；`orDash` 那句面向「位置参数缺 id」的文案不适用这里）。
func chatProgressName(v any) string {
	if s := strings.TrimSpace(cell(v)); s != "" {
		return s
	}
	return "?"
}

// chatProgressArgs —— 工具参数压成一行（`：{...}`；空 / `null` ⇒ 不显示）。
func chatProgressArgs(v any) string {
	s := strings.Join(strings.Fields(cell(v)), " ")
	if s == "" || s == "null" {
		return ""
	}
	return "：" + chatProgressClip(s, chatProgressArgsMaxRunes)
}

// chatProgressClip —— 按**字符**截尾（✗ 按字节切会把中文切成坏串）。
func chatProgressClip(s string, n int) string {
	if n <= 0 || utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}
