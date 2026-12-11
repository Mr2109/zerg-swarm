package main

import (
	"testing"
	"time"
)

// TestTaskStallNote —— GAP-20261126-04 的判据：有心跳读数、没判据的病。
//
// 三格：①过期 ⇒ 报 stalled(Nm)；②新鲜 ⇒ 空（不许刷噪音）；③非 running ⇒ 空。
// 外加两格边界：心跳为 nil、心跳为零值（running 但从未写过心跳，本身就是异常）。
func TestTaskStallNote(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time {
		v := now.Add(-d)
		return &v
	}
	cases := []struct {
		name   string
		status string
		hb     *time.Time
		want   string
	}{
		{"running 且 6 分钟没心跳", "running", ago(6 * time.Minute), "stalled(6m)"},
		{"running 且 30 秒前刚跳", "running", ago(30 * time.Second), ""},
		{"queued 不该判停滞", "queued", ago(time.Hour), ""},
		{"cancelled 不该判停滞", "cancelled", ago(time.Hour), ""},
		{"running 但心跳为空", "running", nil, "stalled(no-heartbeat)"},
	}
	for _, c := range cases {
		if got := taskStallNote(now, c.status, c.hb); got != c.want {
			t.Fatalf("%s：taskStallNote ⇒ %q，want %q", c.name, got, c.want)
		}
	}
	// 零值心跳同样算异常（running 却从没写过）
	var zero time.Time
	if got := taskStallNote(now, "running", &zero); got != "stalled(no-heartbeat)" {
		t.Fatalf("零值心跳应报 no-heartbeat，得到 %q", got)
	}
}
