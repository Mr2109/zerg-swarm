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

// TestChatIsUndelivered —— 退码判据：跑完但没交付 ⇒ true（退 9）；其余全 false。
func TestChatIsUndelivered(t *testing.T) {
	cases := []struct {
		name        string
		ended       bool
		interrupted bool
		rc          int
		verdict     string
		want        bool
	}{
		{"正常结束+partial ⇒ 未交付", true, false, exitOK, "partial", true},
		{"正常结束+undelivered ⇒ 未交付", true, false, exitOK, "undelivered", true},
		{"正常结束+delivered ⇒ 已交付", true, false, exitOK, "delivered", false},
		{"正常结束+空 verdict（旧主控）⇒ 不加码", true, false, exitOK, "", false},
		{"中断档 ⇒ 不算假回执", true, true, exitOK, "partial", false},
		{"没跑完（Ended=false）⇒ 不算", false, false, exitOK, "partial", false},
		{"已有错误码 ⇒ 不覆盖", true, false, exitTimeout, "partial", false},
	}
	for _, c := range cases {
		if got := chatIsUndelivered(c.ended, c.interrupted, c.rc, c.verdict); got != c.want {
			t.Errorf("%s: chatIsUndelivered(%v,%v,%d,%q) = %v，要 %v",
				c.name, c.ended, c.interrupted, c.rc, c.verdict, got, c.want)
		}
	}
}
