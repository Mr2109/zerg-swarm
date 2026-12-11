package gateway

import (
	"testing"
	"time"
)

// 判据：冷启等待可配（`ZERG_ROUTE_AUTOLOAD_WAIT_S`）—— 缺省 600s、非法回缺省、夹 [60,3600]。
// 为什么：20G 权重冷启在慢盘上能超过旧 180s 上限，超时即被判 fail-closed，
// 人看到的却是「模型声明有、但未驻留 ⇒ 不直打」（Mr2109 2026-11-23 定：冷机兜底）。
func TestRouteAutoLoadWaitFromEnv(t *testing.T) {
	cases := []struct {
		name string
		val  string
		want time.Duration
	}{
		{"未设置", "", 600 * time.Second},
		{"合法 300", "300", 300 * time.Second},
		{"低于下限 5 ⇒ 60", "5", 60 * time.Second},
		{"高于上限 99999 ⇒ 3600", "99999", 3600 * time.Second},
		{"非法文本 ⇒ 缺省", "abc", 600 * time.Second},
		{"零 ⇒ 缺省", "0", 600 * time.Second},
		{"负数 ⇒ 缺省", "-30", 600 * time.Second},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := routeAutoLoadWaitFromEnv(func(string) string { return c.val })
			if got != c.want {
				t.Fatalf("got=%s want=%s", got, c.want)
			}
		})
	}
	if got := routeAutoLoadWaitFromEnv(nil); got != 600*time.Second {
		t.Fatalf("nil getter ⇒ 缺省 600s，got=%s", got)
	}
}
