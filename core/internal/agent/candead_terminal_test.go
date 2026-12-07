// candead_terminal_test.go — V8（2026-12-07）：终态守卫不能被调用方绕过。
//
// 两件事一起钉：
//  1. `CanDead` 自身：对已 done 的内容必须报 already terminal（✗ 静默改写）；对 running 才改写；
//  2. **调用点形状**：`scheduler.go` 必须传真实状态 `issue.Status`，✗ 传常量 `StatusRunning`
//     —— 守卫存在 ≠ 没人绕过它（GAP-20261207-12 就是这么来的）。
//
// 负控（父代）：把 scheduler 调用点变异回 `CanDead(content, StatusRunning)` ⇒ 本测试必红。
package agent

import (
	"os"
	"strings"
	"testing"
)

func TestCanDeadRejectsTerminal(t *testing.T) {
	done := "# T\n\n- **状态**: " + StatusDone + "\n"
	if out, err := CanDead(done, StatusDone); err == nil {
		t.Fatalf("对 done 调 CanDead 应报 terminal，实得改写=%q", out)
	} else if !strings.Contains(err.Error(), "already terminal") {
		t.Fatalf("报话应含 already terminal，实得：%v", err)
	}

	running := "# T\n\n- **状态**: " + StatusRunning + "\n"
	out, err := CanDead(running, StatusRunning)
	if err != nil {
		t.Fatalf("对 running 调 CanDead 应成功：%v", err)
	}
	if !strings.Contains(out, StatusDead) {
		t.Fatalf("改写后应含 %q，实得：%q", StatusDead, out)
	}

	// 调用点形状断言（源码级）：**所有** CanDead 调用点都必须传真实状态，✗ 传常量。
	// （守卫在 ≠ 没人绕过它；实测三处调用里 T8 只改了一处 —— GAP-20261207-12。）
	for _, file := range []string{"scheduler.go", "worker.go"} {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("读 %s 失败：%v", file, err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if !strings.Contains(line, "CanDead(") || strings.Contains(line, "func CanDead(") {
				continue
			}
			if strings.Contains(line, "StatusRunning") || strings.Contains(line, "statusRunning") {
				t.Fatalf("%s:%d 仍把常量当当前状态传给 CanDead（终态守卫被绕过）：%s",
					file, i+1, strings.TrimSpace(line))
			}
		}
	}
}
