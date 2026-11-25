package api

import "testing"

// 判据（2026-11-24 Mr2109 定 · 测试期口径）：
// **主对话与子对话默认同一个模型**（example-35b-v2）——
// 用来验证同一模型下主/子两侧的表现与派发链路；此前 v0.4 曾定主对话独占 120B。
//
// 仍保留「想分开就分开」的能力：`ZERG_CHAT_MAIN_MODEL` 显式给了就优先。
func TestMainChatModelDefaultsToSubModel(t *testing.T) {
	t.Setenv("ZERG_CHAT_MAIN_MODEL", "")
	t.Setenv("ZERG_CHAT_DEFAULT_MODEL", "example-35b-v2")

	sub := defaultChatModel()
	main := mainChatModel()
	if sub != "example-35b-v2" {
		t.Fatalf("子对话默认应为 env 给的 example-35b-v2，实得 %q", sub)
	}
	if main != sub {
		t.Fatalf("主对话默认应与子对话相同（%q），实得 %q", sub, main)
	}

	// 仍可显式分开（保留这条能力，否则以后想分开还得改代码）
	t.Setenv("ZERG_CHAT_MAIN_MODEL", "Nemotron-3.5-Super-VL-120B-A12B")
	if got := mainChatModel(); got != "Nemotron-3.5-Super-VL-120B-A12B" {
		t.Fatalf("env 应覆盖主对话模型，实得 %q", got)
	}
	t.Setenv("ZERG_CHAT_MAIN_MODEL", "")
	if got := defaultChatModel(); got == "Nemotron-3.5-Super-VL-120B-A12B" {
		t.Fatalf("覆盖主对话模型不应影响子对话默认，实得 %q", got)
	}
}
