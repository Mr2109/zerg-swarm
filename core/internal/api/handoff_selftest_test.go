package api

import (
	"strings"
	"testing"
)

// TestHandoffSelfGate —— H 单自检闸 G6 的三子例（任务 task-1797150700321020000 第 3 步）：
// ① 正常 H 单校验通过（ValidateHandoffBrief 返回空清单）；
// ② 假 fact（件不存在且行号越界的 件:行 锚）必须被判红，且问题清单点名该锚；
// ③ 自检模式 RunHandoffSelfGate 返回 nil（闸有效）。
// 全程内存样本，不写正式任务账。
func TestHandoffSelfGate(t *testing.T) {
	good := strings.Join([]string{
		"## 交接单（第 1 步 → 第 2 步）",
		"改动面：无仓库改动",
		"判据：1 条 · 过 1 · 未跑 0",
		"关键事实：留空",
		"负结果：无",
		"没做 / 风险：无",
		"待判：无",
		"原始轨迹：~/.zerg/state/task-trace/task-selftest.jsonl（要细节自己读，别复述）",
	}, "\n")

	t.Run("正常 H 单校验通过", func(t *testing.T) {
		if problems := ValidateHandoffBrief(good); len(problems) != 0 {
			t.Fatalf("正常 H 单被判红（闸无效）：%v", problems)
		}
	})

	t.Run("假 fact 必须被判红", func(t *testing.T) {
		const fakeAnchor = "core/internal/api/definitely-not-here.go:99999"
		bad := strings.Replace(good,
			"关键事实：留空",
			"关键事实：probeTTLFromEnv(2 参) 存在（"+fakeAnchor+"）", 1)
		problems := ValidateHandoffBrief(bad)
		if len(problems) == 0 {
			t.Fatal("假 fact 未被判红（闸无效）")
		}
		for _, p := range problems {
			if strings.Contains(p, fakeAnchor) {
				return // 判红且点名假锚，子例通过
			}
		}
		t.Fatalf("判红问题里未点名假锚 %s：%v", fakeAnchor, problems)
	})

	t.Run("自检模式返回 nil（闸有效）", func(t *testing.T) {
		if err := RunHandoffSelfGate(); err != nil {
			t.Fatalf("RunHandoffSelfGate 返回 error（闸无效）：%v", err)
		}
	})
}
