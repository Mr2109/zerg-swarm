package loopcore

import "testing"

// 视角一：内核说"自然结束"，但行为账零写盘 + 引用闸有无据 ⇒ 必须判未交付。
// 这正是四次施工任务的实际读数组合（natural / wrote_ever=false / 无据 2）。
func TestDeliveryVerdictNaturalButNoWriteNoEvidence(t *testing.T) {
	v := DeliveryVerdictOf("natural", false, 0, 2)
	if v.Verdict != "undelivered" || v.Reason != "no_write_no_evidence" {
		t.Fatalf("三视角同时指向假交付 ⇒ 必须判未交付：%+v", v)
	}
	if len(v.HitViews) != 3 {
		t.Fatalf("判词必须列出全部依据视角（kernel+behavior+claims）：%v", v.HitViews)
	}
}

// 视角二：只读任务（零写盘但无无据断言）不得判死 —— 否则审阅类任务全被误杀。
func TestDeliveryVerdictReadOnlyTaskNotKilled(t *testing.T) {
	v := DeliveryVerdictOf("natural", false, 0, 0)
	if v.Verdict != "partial" || v.Reason != "no_write" {
		t.Fatalf("只读任务应判 partial（不判死）：%+v", v)
	}
}

// 视角三：写过盘但有无据断言 ⇒ 交了但有话没证据 ⇒ partial。
func TestDeliveryVerdictWroteButUnsupported(t *testing.T) {
	v := DeliveryVerdictOf("natural", true, 3, 1)
	if v.Verdict != "partial" || v.Reason != "unsupported_claims" {
		t.Fatalf("写过盘+无据 ⇒ partial：%+v", v)
	}
}

// 视角四：非自然结束一律未交付，哪怕写过盘。
func TestDeliveryVerdictInterruptedAlwaysUndelivered(t *testing.T) {
	for _, k := range []string{"max_rounds", "round_timeout", "wall_clock", "loopguard_escalate"} {
		if v := DeliveryVerdictOf(k, true, 5, 0); v.Verdict != "undelivered" {
			t.Fatalf("%s 必须判未交付：%+v", k, v)
		}
	}
}

// 视角五：全部正常 ⇒ delivered。
func TestDeliveryVerdictDelivered(t *testing.T) {
	v := DeliveryVerdictOf("natural", true, 2, 0)
	if v.Verdict != "delivered" {
		t.Fatalf("正常交付：%+v", v)
	}
}

// 判词一行里必须能看到三路读数（人工核对用）。
func TestDeliveryVerdictLineShowsAllViews(t *testing.T) {
	v := DeliveryVerdictOf("natural", false, 0, 2)
	line := v.Line()
	for _, want := range []string{"kernel=natural", "behavior=零写盘", "claims=无据2条", "交付判=undelivered"} {
		if !contains(line, want) {
			t.Fatalf("判词缺 %q：%s", want, line)
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// 无据条数从系统固定措辞里读（不重跑裁决）。
func TestCountUnsupportedClaims(t *testing.T) {
	cases := map[string]int{
		"产出引用命中失败 2 条（假回执 retract 0 · 无据 send_back 2）": 2,
		"产出引用命中失败 12 条（…）":                             12,
		"没有这句话": 0,
		"":      0,
	}
	for in, want := range cases {
		if got := countUnsupportedClaims(in); got != want {
			t.Fatalf("countUnsupportedClaims(%q)=%d，want %d", in, got, want)
		}
	}
}
