package unattended

import "testing"

// J10 判据（§16 逐字名）：无人值守时高危指挥件硬冻结、非 0 退出。
// 薄壳：矩阵在 TestUnattendedHighRiskFrozen / TestUnknownRiskTreatedAsHigh，
// 这里钉住「§16 要求的名字」+ 三个必须同时成立的断言（冻结 / 非 0 / 点名）。
func TestUnattendedHighRiskFreeze(t *testing.T) {
	v := Judge(ModeUnattended, []Action{
		{Name: "删训练数据", Risk: "high"},
		{Name: "读一份 README", Risk: "low"},
	})
	if !v.Freeze {
		t.Fatal("无人值守 + 高危必须冻结")
	}
	if v.ExitCode <= 0 {
		t.Fatalf("冻结必须非 0 退出，实得 %d（静默跳过就是假绿）", v.ExitCode)
	}
	if v.Why == "" {
		t.Fatal("必须给出冻结原因（谁被拦、为什么）")
	}
	// 负控：同样的动作，有人值守时不许冻
	if att := Judge(ModeAttended, []Action{{Name: "删训练数据", Risk: "high"}}); att.Freeze {
		t.Fatal("有人值守不该冻结")
	}
}
