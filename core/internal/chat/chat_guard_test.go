package chat

// chat_guard_test.go —— SanitizeMessages 守卫回归（2026-09-10 起；2026-11-07 按 GAP-20261107-10 改写）
//
// 三件事必须钉死：
//  ① 孤立 tool 结果**有内容 ⇒ 不许丢**（实测丢过：模型以为工具没回传，自述「全是我编的」）；
//     空内容的孤立结果才丢。
//  ② 相邻同角色（非 tool）合并。
//  ③ 一次 assistant 声明 N 个并行 tool_calls ⇒ N 份结果全部保留（旧实现是 bool，第二份会被丢）。

import (
	"strings"
	"testing"
)

func TestSanitizeMessages(t *testing.T) {
	// ①a chatToolPairGuard：孤立 tool 结果（无配对）⇒ 从会话正文丢弃，不并入、不新增
	msgs := []map[string]any{
		{"role": "user", "content": "hi"},
		{"role": "tool", "content": "孤儿结果"},
		{"role": "assistant", "content": "答"},
	}
	out, fixes := SanitizeMessages(msgs)
	if len(out) != 2 {
		t.Fatalf("无配对 tool 应被丢弃，只剩 user+assistant: out=%d len(fixes)=%v", len(out), fixes)
	}
	for _, m := range out {
		c, _ := m["content"].(string)
		if strings.Contains(c, "【工具回传·无配对调用】") || strings.Contains(c, "孤儿结果") {
			t.Fatalf("无配对 tool 不得进入会话正文: %q", c)
		}
	}
	found := false
	for _, f := range fixes {
		if strings.Contains(f, "chatToolPairGuard") {
			found = true
		}
	}
	if !found {
		t.Fatalf("应产生 chatToolPairGuard 修复记录: %v", fixes)
	}

	// ①b 孤立 tool **空内容** ⇒ 丢
	msgsEmpty := []map[string]any{
		{"role": "user", "content": "hi"},
		{"role": "tool", "content": "   "},
	}
	outE, _ := SanitizeMessages(msgsEmpty)
	if len(outE) != 1 {
		t.Fatalf("空内容孤立结果应丢弃: %d", len(outE))
	}

	// ② 相邻同角色 → 合并
	msgs2 := []map[string]any{
		{"role": "user", "content": "a"},
		{"role": "user", "content": "b"},
	}
	out2, fixes2 := SanitizeMessages(msgs2)
	if len(out2) != 1 || out2[0]["content"] != "a\nb" {
		t.Fatalf("相邻 user 应合并: %v fixes=%v", out2, fixes2)
	}

	// ③a 单次 tool_call 后的 tool 保留
	msgs3 := []map[string]any{
		{"role": "user", "content": "q"},
		{"role": "assistant", "content": "", "tool_calls": []any{map[string]any{"id": "1"}}},
		{"role": "tool", "content": "结果"},
	}
	out3, _ := SanitizeMessages(msgs3)
	if len(out3) != 3 {
		t.Fatalf("合法 tool 配对不应被改: %d", len(out3))
	}

	// ③b 并行两个调用 ⇒ 两份结果都保留（旧实现会丢第二份）
	msgs4 := []map[string]any{
		{"role": "user", "content": "q"},
		{"role": "assistant", "content": "", "tool_calls": []any{
			map[string]any{"id": "1"}, map[string]any{"id": "2"},
		}},
		{"role": "tool", "content": "结果一"},
		{"role": "tool", "content": "结果二"},
	}
	out4, _ := SanitizeMessages(msgs4)
	if len(out4) != 4 {
		t.Fatalf("并行调用的两份结果都应保留，实际 %d 条", len(out4))
	}
	if c, _ := out4[3]["content"].(string); c != "结果二" {
		t.Fatalf("第二份结果被改写：%q", c)
	}
}
