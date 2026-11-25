package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestChatHandoffMD —— 接续文档四格（超时续跑前必须有一份可核的接续文档）。
//
// 口径：
//   - ① 已完成：每条带「工具 + 参数 + 回执」，可照抄复跑
//   - ② 触及件：参数里出现过的文件路径
//   - ③ 下一步：**明写"未给"** —— 机械抽取判不了意图，不许编
//   - ④ 未验证：回执里带失败标记的那些
func TestChatHandoffMD(t *testing.T) {
	now := time.Date(2026, 11, 25, 21, 30, 0, 0, time.Local)
	calls := []chatHandoffCall{
		{Tool: "zerg", Args: `zerg code show core/cmd/zerg/family_chat.go:940-1000`, Result: "rc=0\n--- stdout ---\nfunc cmdChatSend…"},
		{Tool: "fs_read", Args: `fs_read path=core/internal/api/chat_turn_lease.go`, Result: "rc=2 未找到该件"},
	}
	cp := &chatResumeCheckpoint{SessionID: "chat_TEST", Rounds: 7, ToolCalls: 2, OutputChar: 1234, TimeoutSec: 1200}

	md := chatHandoffMD("chat_TEST", calls, cp, now)

	for _, want := range []string{"# 接续文档 · chat_TEST", "机械抽取", "## ① 已完成", "## ② 触及件", "## ③ 下一步第一刀", "## ④ 未验证"} {
		if !strings.Contains(md, want) {
			t.Fatalf("四格缺一格：%q\n---\n%s", want, md)
		}
	}
	if !strings.Contains(md, "family_chat.go:940-1000") {
		t.Fatal("① 里必须能看到原命令参数（否则续跑没法照抄复跑）")
	}
	if !strings.Contains(md, "core/internal/api/chat_turn_lease.go") {
		t.Fatal("② 应列出参数里出现过的文件路径")
	}
	if !strings.Contains(md, "**未给**") {
		t.Fatal("③ 必须明写「未给」—— 机械抽取判不了意图")
	}
	if !strings.Contains(md, "未找到该件") {
		t.Fatal("④ 应把带失败标记的回执列出来")
	}
}

// TestChatHandoffMDEmpty —— 一次工具都没跑（时间全花在读/想）：四格仍在，② ③ 诚实留空。
func TestChatHandoffMDEmpty(t *testing.T) {
	md := chatHandoffMD("chat_EMPTY", nil, nil, time.Now())
	for _, want := range []string{"## ① 已完成", "没有", "## ③ 下一步第一刀", "**未给**"} {
		if !strings.Contains(md, want) {
			t.Fatalf("空轮也要出四格（缺 %q）：\n%s", want, md)
		}
	}
}

// TestChatHandoffCollect —— 三个口径一起守：
//  1. `status=start` 不算完成档（否则一次调用记两次）
//  2. 相邻同一动作去重（实测同一 `code show` 被列 4 遍）
//  3. 按快照重算 ⇒ 多次 observe 不会把同一条累积成 N 条
func TestChatHandoffCollect(t *testing.T) {
	snapshot := []string{
		`{"name":"zerg","status":"start"}`,
		`{"name":"zerg","args":"zerg code show a.go:1","result":"rc=0 X"}`,
		`{"name":"zerg","args":"zerg code show a.go:1","result":"rc=0 X"}`,
		`{"name":"fs_read","args":"fs_read path=a/b.go","result":"rc=0 Y"}`,
	}
	got := chatHandoffCollect(snapshot)
	if len(got) != 2 {
		t.Fatalf("应只收 2 条（start 不算、相邻重复去重），实得 %d：%+v", len(got), got)
	}
	if got[0].Tool != "zerg" || got[1].Tool != "fs_read" {
		t.Fatalf("顺序/内容抽错：%+v", got)
	}

	// 多次 observe（同一累计快照）⇒ 结果必须不变（✗ 不许成倍）
	first := chatHandoffCollect(snapshot)
	second := chatHandoffCollect(snapshot)
	if len(first) != len(second) {
		t.Fatalf("同一快照重算两次长度不同：%d vs %d", len(first), len(second))
	}
}

// TestChatHandoffCleanResult —— 回执里的凭据前言必须剥掉，否则文档全是噪音、真内容看不到。
func TestChatHandoffCleanResult(t *testing.T) {
	raw := strings.Join([]string{
		"rc=0",
		"--- stdout ---",
		"[EXEC x-30e4e9bb] 以上结果的凭据；引用 rc / sha256 时请原样带上它，没带即视为未取证",
		"[SIG] sig_alg=hmac-sha256 tool=zerg rc=0 exec=…",
		"line\ttext",
		"940\t\tid, rc := chatCreateSession(inv, stderr)",
		"（共 4525 字符——已截断）",
	}, "\n")
	got := chatHandoffCleanResult(raw)
	if strings.Contains(got, "[EXEC ") || strings.Contains(got, "以上结果的凭据") {
		t.Fatalf("凭据前言没剥干净：%q", got)
	}
	if !strings.Contains(got, "chatCreateSession") {
		t.Fatalf("真正文被剥掉了（应保留内容行）：%q", got)
	}
}

// TestChatHandoffSuspectsDedup —— 同一失败动作只列一次（实测同条 rc=2 被列 5 遍）。
func TestChatHandoffSuspectsDedup(t *testing.T) {
	calls := []chatHandoffCall{
		{Tool: "zerg", Args: "zerg code show a.go:1:9", Result: "rc=2 区间形态错"},
		{Tool: "zerg", Args: "zerg code show a.go:1:9", Result: "rc=2 区间形态错"},
		{Tool: "zerg", Args: "zerg code show a.go:1-9", Result: "rc=0 ok"},
	}
	bad := chatHandoffSuspects(calls)
	if len(bad) != 1 {
		t.Fatalf("同工具同参数只列一次，实得 %d：%+v", len(bad), bad)
	}
}

// TestChatHandoffAskPrompt —— 收口轮题面必须只问三件（NEXT/RISK/DONE），且带原任务与文档路径。
func TestChatHandoffAskPrompt(t *testing.T) {
	p := chatHandoffAskPrompt("修 GAP-20261123-02 只读白名单", "/tmp/h.md")
	for _, want := range []string{"NEXT:", "RISK:", "DONE:", "/tmp/h.md", "修 GAP-20261123-02"} {
		if !strings.Contains(p, want) {
			t.Fatalf("题面缺 %q：\n%s", want, p)
		}
	}
	// 超长任务要截断（别把 90s 预算喂给一篇长文）
	long := strings.Repeat("字", 500)
	if p2 := chatHandoffAskPrompt(long, "x"); !strings.Contains(p2, "…") {
		t.Fatal("超长任务应截断")
	}
}

// TestChatHandoffAppendModel —— ⑤ 追加：不动前四格，只在尾部加一节。
func TestChatHandoffAppendModel(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "d.md")
	if err := os.WriteFile(p, []byte("## ① 已完成\n- x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := chatHandoffAppendModel(p, "NEXT: zerg code find Foo\nRISK: 别信旧注释\nDONE: no"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	got := string(b)
	for _, want := range []string{"## ① 已完成", "## ⑤ 模型收口轮", "NEXT: zerg code find Foo"} {
		if !strings.Contains(got, want) {
			t.Fatalf("追加后缺 %q：\n%s", want, got)
		}
	}
}

// TestChatHandoffExcerpt —— 没有文档 ⇒ 空串（不许编）；超长截断并给出全文路径。
func TestChatHandoffExcerpt(t *testing.T) {
	if got := chatHandoffExcerpt("/nonexistent/x.md", 100); got != "" {
		t.Fatalf("文档不存在应回空串，实得 %q", got)
	}
	if got := chatHandoffExcerpt("  ", 100); got != "" {
		t.Fatalf("空路径应回空串，实得 %q", got)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "h.md")
	if err := os.WriteFile(p, []byte(strings.Repeat("a", 500)), 0o644); err != nil {
		t.Fatal(err)
	}
	got := chatHandoffExcerpt(p, 100)
	if !strings.Contains(got, "已截断") || !strings.Contains(got, p) {
		t.Fatalf("超长应截断并给全文路径：%q", got)
	}
}

// TestChatResumeComposeWithHandoff —— 续跑题面必须把接续文档贴进去（否则续跑又从零开始读源码）。
func TestChatResumeComposeWithHandoff(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "h.md")
	marker := "MARKER-①-读数-rc=0"
	if err := os.WriteFile(p, []byte(marker), 0o644); err != nil {
		t.Fatal(err)
	}
	cp := &chatResumeCheckpoint{SessionID: "s1", Prompt: "原任务", HandoffPath: p}
	out := chatResumeCompose(cp, "原任务")
	if !strings.Contains(out, marker) {
		t.Fatalf("续跑题面里没有接续文档内容：\n%s", out)
	}
	if !strings.Contains(out, "接续文档") {
		t.Fatal("应有一句说明这是接续文档")
	}
	// 没有文档 ⇒ 不出现那一节（✗ 不许编一个空壳）
	cp2 := &chatResumeCheckpoint{SessionID: "s2", Prompt: "原任务"}
	if out2 := chatResumeCompose(cp2, "原任务"); strings.Contains(out2, "撞钟前的《接续文档》") {
		t.Fatalf("没有文档时不该出现接续文档节：\n%s", out2)
	}
}
