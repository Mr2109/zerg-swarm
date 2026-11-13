package main

import "testing"

// TestVerdictBanner —— 交付判词折行：空串 ⇒ 空串；非空 ⇒ "【交付判】"+line+"\n"。
func TestVerdictBanner(t *testing.T) {
	// 空输入 ⇒ 空串（无判词就不打，stdout 保持纯净）。
	if got := verdictBanner(""); got != "" {
		t.Fatalf("空输入应返回空串，实得 %q", got)
	}

	// 非空 ⇒ "【交付判】"+line+"\n"（末尾带换行，供终端打印）。
	if got := verdictBanner("4/4"); got != "【交付判】4/4\n" {
		t.Fatalf("非空输入应返回 %q，实得 %q", "【交付判】4/4\n", got)
	}

	// 含首尾空白的判词：壳里先 TrimSpace 再折行，函数本身原样折（由调用方负责 trim）。
	if got := verdictBanner("partial"); got != "【交付判】partial\n" {
		t.Fatalf("应原样折行，实得 %q", got)
	}
}
