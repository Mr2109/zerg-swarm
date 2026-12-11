package failcodes

import "testing"

// J2 判据（§16 逐字名）：六码各自映射到正确的脑下一步。
// 薄壳：核心矩阵在 TestSixCodesMapping，这里钉住「§16 要求的名字」这一条契约。
func TestCommandTicketFailureCodes(t *testing.T) {
	want := map[Code]Next{
		RejectedSchema:   NextFixToken,
		RejectedPerm:     NextHuman,
		RejectedResource: NextSwitchMachine,
		ExecFailed:       NextRedispatch,
		Timeout:          NextRedispatch,
		Interrupted:      NextRedispatch,
	}
	for code, expect := range want {
		got, ok := NextStep(code)
		if !ok {
			t.Fatalf("码 %s 无映射（规则 32 要求每码都有下一步）", code)
		}
		if got != expect {
			t.Fatalf("码 %s 映射错：期望 %s，实得 %s", code, expect, got)
		}
	}
	if len(want) != 6 {
		t.Fatalf("六码枚举出 %d 条，应为 6", len(want))
	}
}
