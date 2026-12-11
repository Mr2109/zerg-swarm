package main

import (
	"strings"
	"testing"
)

// TestGapDispatchWithoutAcceptanceCreatesPaused —— 抽不到判据的建议，建单时必须「挂着 paused」。
//
// 事故（2026-11-21 实测）：意见池 dispatch 出来的任务里 78 条 acceptance 为空、
// 描述标着「需人工补判据」，却被当正常件排进队列 ⇒ 跑一步就判失败、重试、再失败，
// 队列空转（一晚上刷出上百个会话）。
//
// 口径（Mr2109 定）：**没判据就不许进队列**，建成 paused 挂着等人补，补完 `task resume`。
func TestGapDispatchWithoutAcceptanceCreatesPaused(t *testing.T) {
	// ① 抽不到判据：正文里没有反引号命令
	acc, real := gapIdeaAcceptanceFrom("fail-closed 命名候选最高杠杆，值得搬")
	if real {
		t.Fatalf("这段正文没有可执行命令，不该抽出判据：%q", acc)
	}

	// ② 抽得到：正文里有 `go test ...`
	acc2, real2 := gapIdeaAcceptanceFrom("补一条测试：`go test ./internal/api -run TestX -count=1`")
	if !real2 || !strings.Contains(acc2, "go test") {
		t.Fatalf("带反引号命令的正文应抽出判据，得 real=%v acc=%q", real2, acc2)
	}
}
