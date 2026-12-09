package backend

// stop_by_pid_bounded_test.go —— GAP-20261208-03 剩余面（2026-12-09 · T11X 复核）。
//
// 病：`stopByPID` 发完 SIGKILL **立刻返回**（不像 stopSubproc 那样有界等），
// 控制面早回 unload，进程却可能还在 ⇒「egg stop 说停成功、进程却活着」。
// 修：SIGKILL 之后有界等 10s，仍在就如实打日志（pid 不隐藏）。
//
// 本件钉**不得空等**：pid 早已不在时，返回必须是毫秒级（否则每次停卵都白等 10 秒）。

import (
	"os/exec"
	"testing"
	"time"
)

func TestStopByPIDReturnsFastWhenAlreadyDead(t *testing.T) {
	// 起一个立刻退出的进程，拿到它的 pid（进程已死，但 pid 号还在有效期里）
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Skipf("起 true 失败（环境问题，不算判据失败）：%v", err)
	}
	pid := cmd.Process.Pid

	m := &Manager{}
	start := time.Now()
	m.stopByPID(pid, nil) // entry=nil ⇒ stopPlanFor 走缺省（TERM + 10s）
	el := time.Since(start)
	if el > 2*time.Second {
		t.Fatalf("已死 pid 应立即返回，实际耗时 %s（有空等）", el)
	}
}
