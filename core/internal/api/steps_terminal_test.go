package api

import "testing"

// TestStepsAllTerminal —— 每一步都必须 done（降级结账不算终态），否则不许结账 done。
//
// 实测事故（2026-12-14 · impl-b5efb3bd）：步2 判据 `test -s reports/impl-…md` 失败（done=false），
// 任务却因 taskDeliveredOnDisk（查的是状态目录里的 report.md）被结账 done
// ⇒ done + 工作树零改动 + 无实施记录 = 假完成。
//
// 二次事故（2026-12-14 · 336000 cocoon-upgrade-plan）：步1「无进展 6m36s ⇒ 降级结账」被当终态，
// 「交付件在盘 ⇒ done」把 waiting_retry 翻成 done，而实际只交了 plan.go、缺 test 与 CLI。
// ⇒ 口径：Degraded 不算终态。
func TestStepsAllTerminal(t *testing.T) {
	cases := []struct {
		name  string
		steps []TaskStep
		want  bool
	}{
		{"无步（老件）", nil, true},
		{"全过", []TaskStep{{N: 1, Done: true}, {N: 2, Done: true}}, true},
		{"一步降级 ⇒ 不算终态", []TaskStep{{N: 1, Done: true}, {N: 2, Degraded: true}}, false},
		{"done 又 degraded ⇒ 仍不算", []TaskStep{{N: 1, Done: true, Degraded: true}}, false},
		{"一步啥都没有 ⇒ 不许 done", []TaskStep{{N: 1, Done: true}, {N: 2}}, false},
		{"全都没做", []TaskStep{{N: 1}, {N: 2}}, false},
	}
	for _, c := range cases {
		if got := stepsAllTerminal(c.steps); got != c.want {
			t.Fatalf("%s：应得 %v，实得 %v", c.name, c.want, got)
		}
	}
}
