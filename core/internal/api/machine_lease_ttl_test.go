package api

import (
	"testing"
	"time"
)

// 判据：租约时长可配（`ZERG_CHAT_MACHINE_LEASE_S`）—— 缺省 1200s、非法回缺省、夹 [60,7200]。
func TestChatMachineLeaseTTLFromEnv(t *testing.T) {
	cases := []struct {
		name string
		val  string
		want time.Duration
	}{
		{"未设置 ⇒ 1200s", "", 1200 * time.Second},
		{"合法 600", "600", 600 * time.Second},
		{"低于下限 5 ⇒ 60", "5", 60 * time.Second},
		{"高于上限 99999 ⇒ 7200", "99999", 7200 * time.Second},
		{"非法文本 ⇒ 缺省", "abc", 1200 * time.Second},
		{"零 ⇒ 缺省", "0", 1200 * time.Second},
		{"负数 ⇒ 缺省", "-5", 1200 * time.Second},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := chatMachineLeaseTTLFromEnv(func(string) string { return c.val }); got != c.want {
				t.Fatalf("got=%s want=%s", got, c.want)
			}
		})
	}
	if got := chatMachineLeaseTTLFromEnv(nil); got != 1200*time.Second {
		t.Fatalf("nil getter ⇒ 缺省 1200s，got=%s", got)
	}
}
