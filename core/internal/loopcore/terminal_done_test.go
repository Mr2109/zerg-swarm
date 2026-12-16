package loopcore

import "testing"

// 第五态「已完成」：任务真做完（有回执的步 > 0、无剩余工作、无需人判断）⇒ 落 TerminalDone。
// 并验证它不被降级/续跑抢走、不可逆补偿优先、零进展不算完成。
func TestDoneCases(t *testing.T) {
	cases := []struct {
		name string
		in   TerminalInput
		want TerminalState
	}{
		{"TestChooseTerminalDone：5 步完成、无剩余、无需人判断 ⇒ 已完成",
			TerminalInput{CompletedSteps: 5, HasRemainingWork: false, NeedsHumanJudgment: false},
			TerminalDone},
		{"TestDoneNotStolenByDegrade：有剩余工作 ⇒ 降级而非完成",
			TerminalInput{CompletedSteps: 5, HasRemainingWork: true, NeedsHumanJudgment: false},
			TerminalDegrade},
		{"TestDoneNotStolenByResume：Checkpointable=true 是「可以接着跑」的强信号 ⇒ 续跑优先于完成",
			TerminalInput{CompletedSteps: 5, Checkpointable: true, HasRemainingWork: false, NeedsHumanJudgment: false},
			TerminalResume},
		{"TestDoneBeatsEscalate：完成了就不该升级给人",
			TerminalInput{CompletedSteps: 3, HasRemainingWork: false, NeedsHumanJudgment: false},
			TerminalDone},
		{"TestIrreversibleBeatsDone：动过不可逆 ⇒ 补偿中止优先于完成",
			TerminalInput{CompletedSteps: 5, HasIrreversible: true, HasRemainingWork: false, NeedsHumanJudgment: false},
			TerminalAbortCompensated},
		{"TestZeroStepsNotDone：零完成步 ⇒ 不是完成（应升级给人）",
			TerminalInput{CompletedSteps: 0, HasRemainingWork: false, NeedsHumanJudgment: false},
			TerminalEscalate},
	}
	for _, c := range cases {
		got, reason := ChooseTerminal(c.in)
		if got != c.want {
			t.Errorf("%s：得到 %s，期望 %s", c.name, got, c.want)
		}
		if got == TerminalDone && reason == "" {
			t.Errorf("%s：TerminalDone 必须给出可行动理由", c.name)
		}
		if reason == "" {
			t.Errorf("%s：必须给出理由（可行动）", c.name)
		}
	}
}

// 验证 TerminalNote 给 TerminalDone 加了「【已完成】」前缀。
func TestTerminalDoneNote(t *testing.T) {
	got := TerminalNote(TerminalDone, "")
	if got != "【已完成】" {
		t.Errorf("TerminalNote(TerminalDone,\"\") 应为【已完成】，实际 %q", got)
	}
	got = TerminalNote(TerminalDone, "全部步已交付")
	if got != "【已完成】 全部步已交付" {
		t.Errorf("TerminalDone 带详情应为【已完成】 全部步已交付，实际 %q", got)
	}
}
