package api

import (
	"testing"
	"time"
)

// 停滞提示判据（2026-12-13 Mr2109 拍板）：只认非终态 + 超时/重派多。
func TestShouldStallNotify(t *testing.T) {
	cases := []struct {
		state   string
		age     time.Duration
		retries int
		want    bool
	}{
		// 非终态 + 停留够久 ⇒ 发
		{"queued", 16 * time.Minute, 0, true},
		{"waiting_retry", 20 * time.Minute, 1, true},
		{"paused", 15 * time.Minute, 0, true},
		// 非终态 + 重派够多 ⇒ 发（即使刚更新）
		{"retry", 1 * time.Minute, 3, true},
		// 非终态但还新鲜、也没重派 ⇒ 不发（别刷屏）
		{"queued", 2 * time.Minute, 0, false},
		{"retry", 5 * time.Minute, 2, false},
		// 终态 ⇒ 永远不发（终态有自己的消息）
		{"done", 99 * time.Minute, 9, false},
		{"failed", 99 * time.Minute, 9, false},
		{"cancelled", 99 * time.Minute, 9, false},
		// running 交给 GAP-07 的步滞留，不在这里发
		{"running", 99 * time.Minute, 9, false},
		// 空/怪值 ⇒ 不发（不猜）
		{"", 99 * time.Minute, 9, false},
		{"weird", 99 * time.Minute, 9, false},
	}
	for _, c := range cases {
		if got := shouldStallNotify(c.state, c.age, c.retries); got != c.want {
			t.Errorf("shouldStallNotify(%q,%v,%d) = %v, want %v", c.state, c.age, c.retries, got, c.want)
		}
	}
}
