package loopcore

import "testing"

// ★ 2026-12-10（设计稿 v0.4 · D3）：声明了 expect=read 的任务，交完整结论就算交付；
// 但**真写过盘的**仍按原判（声明不能用来逃判据）。
func TestDeliveryVerdictExpectRead(t *testing.T) {
	t.Setenv("ZERG_EXPECT", "")

	cases := []struct {
		name   string
		expect string
		wrote  bool
		exit   string
		unsup  int
		want   string
	}{
		{"只读任务：natural + 零写盘 + 无无据 ⇒ delivered", ExpectRead, false, "natural", 0, "delivered"},
		{"只读任务但有无据断言 ⇒ 原判 undelivered（比 partial 更严，符合既有规则②）", ExpectRead, false, "natural", 2, "undelivered"},
		{"只读任务但非自然结束 ⇒ 原判 undelivered", ExpectRead, false, "max_rounds", 0, "undelivered"},
		{"声明 read 却真写过盘 ⇒ 不豁免（wrote+无据 ⇒ partial）", ExpectRead, true, "natural", 1, "partial"},
		{"未声明 ⇒ 按 write 判（零写盘 ⇒ partial）", "", false, "natural", 0, "partial"},
	}
	for _, c := range cases {
		v := DeliveryVerdictOfExpect(c.exit, c.wrote, boolToInt(c.wrote), c.unsup, c.expect)
		if v.Verdict != c.want {
			t.Errorf("%s：得到 %s（%s），期望 %s", c.name, v.Verdict, v.Reason, c.want)
		}
	}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
