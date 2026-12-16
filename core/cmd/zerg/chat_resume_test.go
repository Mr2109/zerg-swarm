// chat_resume_test.go —— `T44`：chat 单轮撞墙钟后**能续跑**的四格牙。
//
// 病灶（本段反复发生）：`zerg chat send --session <id> --timeout 600` 撞单轮墙钟 ⇒ 退 `11`，
// 已流出的部分**只落库**，没有任何「接着跑」的路 ⇒ 只能换新题重开。
//
// 四格（逐格都有真断言，✗ 不是「跑一下 rc=0」）：
//
//	① `TestChatResumeTimeoutLandsCheckpoint` —— 到点后检查点**真落盘**且字段全（题原文/轮数/工具调用数/
//	   工具名/正文字数/正文尾段/已完成/未完成/超时时刻/超时秒数/续跑命令），回执多一行可照抄的命令；
//	② `TestChatResumeInjectsAndRequiresCheckpoint` —— `--resume` 真发出去的题含「接着做，别重头」
//	   （无题档直接用检查点原文）；**没有检查点 ⇒ rc=2 并点名**；
//	③ `TestChatResumeClearedOnNormalEnd` —— 正常结束（`done`）⇒ 检查点被清；
//	④ `TestChatSendWithoutResumeByteIdentical` —— 不给 `--resume` ⇒ 请求体与 stdout/stderr **逐字节**同旧面
//	   （有检查点也不注入 —— 这一格是「别吓到现有脚本」的负控）。
package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// crsCheckpoint —— 造一份检查点（字段与 `chatResumeCheckpoint` 同形 · 走生产写盘路径）。
func crsWriteCheckpoint(t *testing.T, sid string) *chatResumeCheckpoint {
	t.Helper()
	cp := &chatResumeCheckpoint{
		Schema:      chatResumeSchema,
		SessionID:   sid,
		Prompt:      "把 T44 的四格测试补齐",
		Rounds:      3,
		ToolCalls:   5,
		Tools:       []string{"fs_write", "gate_run"},
		OutputChar:  812,
		OutputTail:  "……所以还差最后一格负控没跑。",
		DoneSummary: "已跑 3 轮 · 已发出 5 次工具调用",
		TodoSummary: "原任务里超时前还没交付的部分",
		TimeoutSec:  600,
		TimedOutAt:  "2026-11-06T12:00:00+08:00",
		ResumeCmd:   chatResumeCommand(sid, 600),
	}
	if err := chatResumeWrite(cp); err != nil {
		t.Fatalf("造检查点失败：%v", err)
	}
	return cp
}

// crsRunResume —— 按 `--resume` 那一档直调 `cmdChatSend`（`withPrompt=false` ⇒ 不给题）。
func crsRunResume(t *testing.T, sid string, withPrompt bool) (int, string, string) {
	t.Helper()
	inv := &invocation{
		path:   []string{"chat", "send"},
		kv:     map[string][]string{"--session": {sid}},
		resume: true,
	}
	if withPrompt {
		inv.args = []string{"1+1"}
	}
	var out, errOut bytes.Buffer
	rc := cmdChatSend(inv, &out, &errOut)
	return rc, out.String(), errOut.String()
}

// ① 超时 ⇒ 检查点真落 + 字段全 + 回执给可照抄的续跑命令（走**真**墙钟钩子，不是只调写盘函数）。
func TestChatResumeTimeoutLandsCheckpoint(t *testing.T) {
	sid := "chat_20261106_120000_c0ffee"
	t.Setenv("ZERG_STATE_DIR", t.TempDir())

	var errBuf bytes.Buffer
	rc := wallclockGuard(250*time.Millisecond, func() int {
		chatResumeBegin(sid, "把 T44 的四格测试补齐")
		defer chatResumeFinish()
		wallclockSetTimeoutHook(func(d time.Duration) []string { return chatResumeOnTimeout(d) })
		turn := &chatTurn{Rounds: 3}
		turn.Output.WriteString("先读代码，再补四格；目前还差最后一格负控。")
		turn.Tools = []string{
			`{"name":"fs_write","status":"start"}`,
			`{"name":"fs_write","args":{},"result":"ok"}`,
			`{"name":"gate_run","args":{},"result":"ok"}`,
		}
		chatResumeObserve(turn)
		time.Sleep(2 * time.Second) // 挂住 ⇒ 墙钟先到点
		return exitOK
	}, &errBuf)

	if rc != exitTimeout {
		t.Fatalf("撞墙钟应 rc=%d，实得 %d\nstderr=%s", exitTimeout, rc, errBuf.String())
	}
	// ④（本格的回执面）：必须有**可照抄**的续跑命令，带 SID 与 `--resume`。
	receipt := errBuf.String()
	if !strings.Contains(receipt, "续跑（可照抄）："+chatResumeCommand(sid, 1)) {
		t.Fatalf("到点回执必须给可照抄的续跑命令（含 SID 与 --resume · 墙钟给两倍），实得：\n%s", receipt)
	}
	if !strings.Contains(receipt, chatResumePath(sid)) {
		t.Fatalf("到点回执必须点名检查点落点，实得：\n%s", receipt)
	}

	cp, err := chatResumeLoad(sid)
	if err != nil || cp == nil {
		t.Fatalf("到点后检查点应可读回（err=%v cp=%v）", err, cp)
	}
	// 字段全：任务原文 / 已完成 / 未完成 / 工具调用数 / 超时时刻 / 超时秒数。
	for name, cond := range map[string]bool{
		"prompt":       cp.Prompt == "把 T44 的四格测试补齐",
		"rounds":       cp.Rounds == 3,
		"tool_calls":   cp.ToolCalls == 2, // 只数完成档（`tool_start` 不重复计）
		"tools":        strings.Join(cp.Tools, ",") == "fs_write,gate_run",
		"output_chars": cp.OutputChar > 0,
		"output_tail":  strings.Contains(cp.OutputTail, "最后一格负控"),
		"done":         strings.Contains(cp.DoneSummary, "3 轮") && strings.Contains(cp.DoneSummary, "2 次工具调用"),
		"todo":         cp.TodoSummary != "",
		"timeout_sec":  cp.TimeoutSec > 0 && cp.TimeoutSec <= 1,
		"timed_out_at": cp.TimedOutAt != "",
		"resume_cmd":   strings.Contains(cp.ResumeCmd, "--resume") && strings.Contains(cp.ResumeCmd, sid),
	} {
		if !cond {
			t.Fatalf("检查点字段 %q 不对：%+v", name, *cp)
		}
	}
}

// ② `--resume` 注入段含「接着做」；无检查点 ⇒ rc=2 并点名（两半都在一格）。
func TestChatResumeInjectsAndRequiresCheckpoint(t *testing.T) {
	st := cshStart(t, cshShared)

	// ②-a 无检查点 ⇒ rc=2 + 点名「没有可续的检查点」，且**一个 /send 都不发**。
	rc, _, errOut := crsRunResume(t, cshSid, false)
	if rc != 2 {
		t.Fatalf("无检查点应 rc=2，实得 %d\nstderr=%s", rc, errOut)
	}
	if !strings.Contains(errOut, "没有可续的检查点") || !strings.Contains(errOut, cshSid) {
		t.Fatalf("无检查点必须点名「没有可续的检查点」＋会话 id，实得：\n%s", errOut)
	}
	if sends, _ := st.stats(); sends != 0 {
		t.Fatalf("无检查点时不该发 /send，实得 %d 个", sends)
	}

	// ②-b 有检查点 ⇒ 题里注入「接着做，别重头」，且无题档用检查点原文。
	crsWriteCheckpoint(t, cshSid)
	rc, out, errOut := crsRunResume(t, cshSid, false)
	if rc != 0 {
		t.Fatalf("有检查点时 --resume 应 rc=0，实得 %d\nstderr=%s", rc, errOut)
	}
	_, body := st.stats()
	content, _ := body["content"].(string)
	for _, want := range []string{"接着做，别重头", "上次在第 600 秒", "已完成", "未完成", "把 T44 的四格测试补齐"} {
		if !strings.Contains(content, want) {
			t.Fatalf("--resume 注入段应含 %q，实得请求体：\n%s", want, content)
		}
	}
	if !strings.Contains(errOut, "`--resume` 接着上次") {
		t.Fatalf("人面应点名「接着上次」，实得：\n%s", errOut)
	}
	if strings.TrimSpace(out) == "" {
		t.Fatalf("正文应照出 done.content，实得空")
	}
}

// ③ 正常结束 ⇒ 检查点被清（失败/中断档才留）。
func TestChatResumeClearedOnNormalEnd(t *testing.T) {
	cshStart(t, cshShared)
	crsWriteCheckpoint(t, cshSid)

	rc, _, errOut := cshRunSend(t, "")
	if rc != 0 {
		t.Fatalf("正常一轮应 rc=0，实得 %d\nstderr=%s", rc, errOut)
	}
	if _, err := os.Stat(chatResumePath(cshSid)); !os.IsNotExist(err) {
		t.Fatalf("正常结束应清掉检查点 %s（stat err=%v）", chatResumePath(cshSid), err)
	}
}

// ④ 不给 `--resume` ⇒ 请求体与 stdout/stderr **逐字节**同旧面（有检查点也不注入）。
func TestChatSendWithoutResumeByteIdentical(t *testing.T) {
	st := cshStart(t, cshShared)

	// 旧面：盘上**没有**检查点。
	rc1, out1, err1 := cshRunSend(t, "")
	if rc1 != 0 {
		t.Fatalf("旧面应 rc=0，实得 %d\nstderr=%s", rc1, err1)
	}
	_, body1 := st.stats()
	content1, _ := body1["content"].(string)

	// 盘上**有**检查点，但本轮不给 `--resume` ⇒ 一个字节都不许变。
	crsWriteCheckpoint(t, cshSid)
	rc2, out2, err2 := cshRunSend(t, "")
	if rc2 != rc1 || out2 != out1 || err2 != err1 {
		t.Fatalf("不给 --resume 时逐字节必须同旧面：rc %d/%d · stdout 同=%v · stderr 同=%v\n旧 stderr=%q\n新 stderr=%q",
			rc1, rc2, out1 == out2, err1 == err2, err1, err2)
	}
	_, body2 := st.stats()
	content2, _ := body2["content"].(string)
	if content2 != content1 || strings.Contains(content2, "接着做") {
		t.Fatalf("不给 --resume 时请求体不许注入前导：旧=%q 新=%q", content1, content2)
	}
	if content1 != "1+1" {
		t.Fatalf("旧面请求体应逐字是题面 %q，实得 %q", "1+1", content1)
	}
	// 顺带钉住机器面没说谎：检查点还在（这一轮没清它 —— 清的是正常结束那一档，本轮也正常结束，
	// 所以这里断言的是「清掉」而不是「还在」；用 stat 判一次即可）。
	if _, err := os.Stat(chatResumePath(cshSid)); !os.IsNotExist(err) {
		t.Fatalf("正常结束这一轮也该清掉旧检查点（stat err=%v）", err)
	}
	// 机器面（`--json`）里不该冒出新字段。
	raw, _ := json.Marshal(body2)
	if bytes.Contains(raw, []byte("resume")) {
		t.Fatalf("请求体不该出现 resume 相关格：%s", raw)
	}
}
