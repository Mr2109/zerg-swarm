package main

import "testing"

// TestChatStateCNCompacting —— `chat turns` 的中文映射必须认得「压缩中」（GAP-20261125-02）。
//
// 病：服务端新增 state=compacting 后，壳里聊天状态表若没有这一格，就会原样吐英文
// `compacting`，人读不出来，等于新态没落地。
func TestChatStateCNCompacting(t *testing.T) {
	cases := map[string]string{
		"running":    "运行中",
		"stalled":    "停滞",
		"compacting": "压缩中",
		"dead":       "已死",
	}
	for in, want := range cases {
		if got := chatStateCN(in); got != want {
			t.Fatalf("chatStateCN(%q) = %q，want %q", in, got, want)
		}
	}
	// 未知态原样透出（不许编一个像中文的词糊过去）
	if got := chatStateCN("whatever"); got != "whatever" {
		t.Fatalf("未知态应原样透出，实得 %q", got)
	}
}
