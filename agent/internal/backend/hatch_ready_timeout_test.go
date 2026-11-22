package backend

import (
	"testing"
	"time"
)

// 就绪等待上限的判据：默认值不许动、非法配置一律回默认、合法值夹在 [10s, 3600s]。
// 大蛋（90G 级）在真机上 2 分钟读不完权重，靠 ZERG_HATCH_READY_TIMEOUT_S 放宽——这是唯一出口。
func TestHatchReadyTimeout(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want time.Duration
	}{
		{"未设置 ⇒ 默认 120s", "", 120 * time.Second},
		{"非法 ⇒ 默认 120s", "abc", 120 * time.Second},
		{"零 ⇒ 默认 120s", "0", 120 * time.Second},
		{"负数 ⇒ 默认 120s", "-5", 120 * time.Second},
		{"过小 ⇒ 夹到 10s", "3", 10 * time.Second},
		{"合法 ⇒ 原样", "900", 900 * time.Second},
		{"过大 ⇒ 夹到 3600s", "99999", 3600 * time.Second},
		{"带空格 ⇒ 认", " 600 ", 600 * time.Second},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := hatchReadyTimeout(func(string) string { return c.raw })
			if got != c.want {
				t.Fatalf("raw=%q got=%v want=%v", c.raw, got, c.want)
			}
		})
	}
}

func TestHatchReadyTimeoutNilGetter(t *testing.T) {
	if got := hatchReadyTimeout(nil); got != 120*time.Second {
		t.Fatalf("nil getter got=%v want=120s", got)
	}
}
