package main

import (
	"strings"
	"testing"
)

// GAP-20261026-02 的样本流：轮次边界 + 一次工具调用（开始/完成）+ 心跳 + 正文 + 收束。
//
// ★ 现场就是这条缺口：长任务跑着跑着墙钟到点（rc=11）—— 进程被杀时，人只能看到
//
//	「一条没写完的 assistant 消息」。`--progress` 要把每一步**先**落到 stderr。
const sseProgressSample = "event: round\ndata: {\"round\":1,\"turn_ms\":12,\"out_chars\":0}\n\n" +
	"event: hb\ndata: {\"seq\":1,\"phase\":\"tool\",\"round\":1,\"progress_age_ms\":5000,\"stalled\":false}\n\n" +
	"event: hb\ndata: {\"seq\":2,\"phase\":\"tool\",\"round\":1,\"progress_age_ms\":95000,\"stalled\":true}\n\n" +
	"event: tool_start\ndata: {\"name\":\"fs read\",\"args\":\"{\\\"path\\\":\\\"a.go\\\"}\"}\n\n" +
	"event: tool\ndata: {\"name\":\"fs read\",\"args\":\"{}\",\"result\":\"hello\"}\n\n" +
	"event: delta\ndata: {\"type\":\"output\",\"text\":\"成稿\"}\n\n" +
	"event: done\ndata: {\"message_id\":\"m1\",\"content\":\"成稿\"}\n\n"

// TestChatProgressLinesPerRoundAndTool —— 开了 `--progress`：每轮一行、每个工具调用
// 两行（开始 + 完成）、心跳只在服务端标了 `stalled` 时出一行。
func TestChatProgressLinesPerRoundAndTool(t *testing.T) {
	var out, errb strings.Builder
	turn, err := chatReadSSEProg(strings.NewReader(sseProgressSample), false, false, &out, &errb,
		newChatProgressSink(true, &errb))
	if err != nil {
		t.Fatalf("读样本流失败：%v", err)
	}
	got := errb.String()
	for _, want := range []string{
		"第 1 轮开始", "工具 #1 fs read 开始", "fs read 完成", "无进展",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("--progress 应打出 %q，实际 stderr：%q", want, got)
		}
	}
	// 非 stalled 的心跳不许出声（5s 一行会淹掉终端）。
	if n := strings.Count(got, "无进展"); n != 1 {
		t.Errorf("只有 stalled 的心跳该出声，实际 %d 行：%q", n, got)
	}
	// 正文归并不变。
	if turn.reportContent() != "成稿" {
		t.Errorf("正文应仍是 done.content 那一份，实际 %q", turn.reportContent())
	}
	// `round` / `hb` 不是工具调用：不许混进 `tool_calls`（旧代码把它们当未登记事件塞进去）。
	if strings.Contains(strings.Join(turn.Tools, " "), `"round"`) ||
		strings.Contains(strings.Join(turn.Tools, " "), `"hb"`) {
		t.Errorf("round/hb 不该进 tool_calls，实际 %v", turn.Tools)
	}
	if len(turn.Tools) != 2 {
		t.Errorf("一次工具调用应只留 2 格（start + 结果），实际 %d 格：%v", len(turn.Tools), turn.Tools)
	}
}

// TestChatProgressOffIsByteIdentical —— 不给 `--progress`：sink 为 nil ⇒ stderr 一个字不多、
// 正文 / tool_calls 与旧读法**逐字一致**（`不改落库语义` 的最小保证）。
func TestChatProgressOffIsByteIdentical(t *testing.T) {
	var outPlain, errPlain, outProg, errProg strings.Builder
	plain, err := chatReadSSE(strings.NewReader(sseProgressSample), false, false, &outPlain, &errPlain)
	if err != nil {
		t.Fatalf("旧读法失败：%v", err)
	}
	prog, err := chatReadSSEProg(strings.NewReader(sseProgressSample), false, false, &outProg, &errProg, nil)
	if err != nil {
		t.Fatalf("nil 进度面失败：%v", err)
	}
	if errProg.Len() != 0 {
		t.Errorf("nil 进度面不许往 stderr 写：%q", errProg.String())
	}
	if outPlain.String() != outProg.String() {
		t.Errorf("stdout 应逐字节一致：%q ≠ %q", outPlain.String(), outProg.String())
	}
	if plain.reportContent() != prog.reportContent() || len(plain.Tools) != len(prog.Tools) {
		t.Errorf("归并结果应一致：content %q/%q · tools %v/%v",
			plain.reportContent(), prog.reportContent(), plain.Tools, prog.Tools)
	}
}
