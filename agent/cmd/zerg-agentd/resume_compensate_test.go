// resume_compensate_test.go —— GAP-20261123-09 第二层的判据（换件后必保引擎）。
//
// 病（实测）：主循环 30×10s 用完就**放弃**，写一句「请跑 zerg model start」了事
// ⇒ 换 agent 之后整机模型长期 503，要人手工救。
//
// 判据：
//  1. 前一两次拉起失败时，**后台补偿仍会继续试**，直到回来（不是试一次就放弃）；
//  2. 回来之后不再继续打（次数有界，别变成死循环）；
//  3. 预算常量合理：60 轮 × 60s = 1 小时。
package main

import (
	"errors"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/agent/internal/backend"
)

func TestResumeCompensateRetriesUntilBack(t *testing.T) {
	t.Setenv("ZERG_STATE_DIR", t.TempDir())

	oldGap, oldFn, oldProbe := resumeLongGap, resumeStartFn, resumeHealthProbe
	resumeLongGap = 2 * time.Millisecond
	// 补偿的成功判据现在是「/health 探通」⇒ 单测里用假探针（真探本机端口会一直不通）。
	resumeHealthProbe = func(int, time.Duration) bool { return true }
	t.Cleanup(func() { resumeLongGap, resumeStartFn, resumeHealthProbe = oldGap, oldFn, oldProbe })

	calls := 0
	resumeStartFn = func(_ *backend.Manager, _ string) (map[string]any, error) {
		calls++
		if calls < 3 {
			return nil, errors.New("egg_expand_failed（模拟：还没好）")
		}
		return map[string]any{"ok": true, "port": float64(9400)}, nil
	}

	resumeCompensate(nil, []backend.ResidentEngine{{Model: "ornith-1.5-35b"}})

	if calls < 3 {
		t.Fatalf("① 补偿必须在失败后继续重试（期望 ≥3 次），实得 %d 次", calls)
	}
	if calls > 4 {
		t.Fatalf("② 回来之后必须停手（有界），实得 %d 次", calls)
	}
}

func TestResumeLongBudget(t *testing.T) {
	if got := resumeLongBudget(); got != time.Hour {
		t.Fatalf("③ 后台补偿预算应为 1 小时，实得 %v", got)
	}
}
