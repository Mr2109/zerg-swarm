package api

import "testing"

// TestStepsAllTerminal —— 每一步都得有结局（done 或 degraded），否则不许结账 done。
//
// 实测事故（2026-12-14 · impl-b5efb3bd）：步2 判据 `test -s reports/impl-…md` 失败（done=false），
// 任务却因 taskDeliveredOnDisk（查的是状态目录里的 report.md）被结账 done
// ⇒ done + 工作树零改动 + 无实施记录 = 假完成。
func TestStepsAllTerminal(t *testing.T) {
	cases := []struct {
		name  string
		steps []TaskStep
		want  bool
	}{
		{"无步（老件）", nil, true},
		{"全过", []TaskStep{{N: 1, Done: true}, {N: 2, Done: true}}, true},
		{"一步降级也算结", []TaskStep{{N: 1, Done: true}, {N: 2, Degraded: true}}, true},
		{"一步啥都没有 ⇒ 不许 done", []TaskStep{{N: 1, Done: true}, {N: 2}}, false},
		{"全都没做", []TaskStep{{N: 1}, {N: 2}}, false},
	}
	for _, c := range cases {
		if got := stepsAllTerminal(c.steps); got != c.want {
			t.Fatalf("%s：应得 %v，实得 %v", c.name, c.want, got)
		}
	}
}
