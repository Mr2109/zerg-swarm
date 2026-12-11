package chat

import "testing"

// 丙：判"卡"（该掐）与判"慢"（不该掐）必须分开；今晚的病象是"首字节超闸"。
//
// ★ 2026-12-10（设计稿 v0.4 · D1）：加"空流"一态 —— 零块且闸没掐 ⇒ 空流（上游静默，不是模型不行）。
// 判据钉死顺序：**先闸后空流**（真被闸掐死的仍记"卡"，那是可归责的）。
func TestStallVerdictOf(t *testing.T) {
	cases := []struct {
		name      string
		chunks    int
		fb, stall int64
		gate      int
		thresh    int64
		want      StallVerdict
	}{
		{"首字节超闸 ⇒ 卡（今晚病象：120s 闸等了 121s）", 10, 121000, 0, 120, 60000, VerdictStalled},
		{"首字节 130s、闸已按卵放宽到 600s ⇒ 慢（不该杀，闸给够了）", 10, 130000, 0, 121, 60000, VerdictStalled},
		{"首字节 700s、闸 600s（放宽后仍被掐）⇒ 卡", 10, 700000, 0, 600, 60000, VerdictStalled},
		{"首字节在闸内、无空档 ⇒ 正常", 10, 4000, 0, 600, 60000, VerdictOK},
		{"出字中途停 70s（超 60s 阈）⇒ 卡", 10, 3000, 70000, 600, 60000, VerdictStalled},
		{"出字中途停 10s（未超阈）⇒ 慢（不该杀）", 10, 3000, 10000, 600, 60000, VerdictSlow},
		{"无闸（gate=0）且无空档 ⇒ 正常", 10, 999999, 0, 0, 60000, VerdictOK},
		// ── 空流（GAP-20261210-22 实测形态：chunks=0 / first_byte=0 / 90s / end=finish）──
		{"零块、闸没掐 ⇒ 空流（上游静默，不是慢也不是卡）", 0, 0, 0, 600, 60000, VerdictEmpty},
		{"零块且无闸 ⇒ 仍是空流", 0, 0, 0, 0, 60000, VerdictEmpty},
		{"零块但首字节确实超闸 ⇒ 判卡（可归责于闸，不归给上游）", 0, 700000, 0, 600, 60000, VerdictStalled},
	}
	for _, c := range cases {
		if got := StallVerdictOf(c.chunks, c.fb, c.stall, c.gate, c.thresh); got != c.want {
			t.Errorf("%s：得到 %s，期望 %s", c.name, got, c.want)
		}
	}
}
