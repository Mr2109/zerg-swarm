package api

import (
	"testing"
	"time"
)

// G1 重启宽限（2026-12-13 Mr2109 拍板）：**重启不是无进展**。
// 实测事故：重启后，重启前已跑 11 分钟的任务立刻被判「无进展 ⇒ 降级结账」，重启自己把任务判死。
func TestRestartGraceNotStall(t *testing.T) {
	old := coreBootAt
	defer func() { coreBootAt = old }()

	// 刚启动 10 秒：哪怕键龄 20 分钟，也不该判滞留（宽限内等执行侧接上）
	coreBootAt = time.Now().Add(-10 * time.Second)
	if stallExceeded(time.Now().Add(-20 * time.Minute)) {
		t.Fatal("重启宽限内不该判无进展")
	}

	// 启动 5 分钟：重启前跑的那 20 分钟不算本进程的账 ⇒ 仍不判
	coreBootAt = time.Now().Add(-5 * time.Minute)
	if stallExceeded(time.Now().Add(-20 * time.Minute)) {
		t.Fatal("重启前的时长不该计入无进展")
	}

	// 启动 5 分钟，键是**重启后**才变 pending 的，且已过 6 分钟预算 ⇒ 该判
	coreBootAt = time.Now().Add(-10 * time.Minute)
	if !stallExceeded(time.Now().Add(-7 * time.Minute)) {
		t.Fatal("重启后确实无进展超预算，应判滞留")
	}
}
