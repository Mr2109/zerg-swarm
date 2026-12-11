package main

import (
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
)

// TestCheckpointSchema 验收第六段 J13：chat_resume.go 检查点落盘三段完整性。
//
// 落盘(chatResumeWrite)/读取(chatResumeLoad)/清理(chatResumeClear)均经
// statepath.File → statepath.Dir()（读 ZERG_STATE_DIR）；本测试把 ZERG_STATE_DIR
// 指到 t.TempDir()，故绝不触碰真实状态目录。
func TestCheckpointSchema(t *testing.T) {
	tmp := t.TempDir()
	// statepath.Dir() 读 ZERG_STATE_DIR；指到临时目录，绝不碰真实状态目录。
	t.Setenv("ZERG_STATE_DIR", tmp)

	const sid = "chat_20260101_000000_deadbeef"

	cp := &chatResumeCheckpoint{
		Schema:      chatResumeSchema,
		SessionID:   sid,
		Prompt:      "用 zerg 建一个 5 行 CLI 并跑通",
		Rounds:      3,
		ToolCalls:   5,
		Tools:       []string{"code show", "gate run"},
		OutputChar:  4200,
		OutputTail:  "正文的尾段",
		DoneSummary: "已跑 3 轮 · 已发出 5 次工具调用",
		TodoSummary: "原任务里超时前还没交付的部分",
		TimeoutSec:  600,
		TimedOutAt:  "2026-01-01T00:00:00Z",
		ResumeCmd:   "zerg chat send --session " + sid + " --resume --timeout 1200s",
	}

	// ① 落盘，且落盘文件必须落在临时目录内（✗ 不许写真实状态目录）
	if err := chatResumeWrite(cp); err != nil {
		t.Fatalf("chatResumeWrite(落检查点): %v", err)
	}
	path := chatResumePath(sid)
	if !strings.HasPrefix(path, tmp) {
		t.Fatalf("检查点路径 %s 不在临时目录 %s 内 —— 违反「不许写真实状态目录」", path, tmp)
	}

	rawBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读回落盘文件 %s: %v", path, err)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(rawBytes, &obj); err != nil {
		t.Fatalf("落盘 JSON 解析失败: %v", err)
	}

	// 两段齐全：已完成(done_summary，已取证据/已做到哪) + 待办(todo_summary，下一步)，且都非空
	for _, key := range []string{"done_summary", "todo_summary"} {
		raw, ok := obj[key]
		if !ok {
			t.Errorf("检查点 JSON 缺字段 %q（真实字段名）—— 第①条失败", key)
			continue
		}
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			t.Errorf("字段 %q 落盘非字符串: %v", key, err)
			continue
		}
		if strings.TrimSpace(s) == "" {
			t.Errorf("字段 %q 落盘为空 —— 第①条失败", key)
		}
	}

	// ② 可续读：读回来取「任务原文(Prompt) + 已跑轮数(Rounds)」两项非空
	loaded, err := chatResumeLoad(sid)
	if err != nil {
		t.Fatalf("chatResumeLoad(读检查点): %v", err)
	}
	if loaded == nil {
		t.Fatalf("chatResumeLoad 返回 nil —— 第②条失败")
	}
	if strings.TrimSpace(loaded.Prompt) == "" {
		t.Errorf("续跑取到的 Prompt（任务原文）为空 —— 第②条失败")
	}
	if loaded.Rounds == 0 {
		t.Errorf("续跑取到的 Rounds（已跑轮数）为 0 —— 第②条失败")
	}

	// ③ 正常结束会清掉（chatResumeClear 存在）
	chatResumeClear(sid, io.Discard)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("chatResumeClear 后文件仍存在(%v) —— 第③条失败", err)
	}
}
