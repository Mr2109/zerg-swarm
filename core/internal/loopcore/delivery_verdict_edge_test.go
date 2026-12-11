package loopcore

import "testing"

// 边角①：内核非自然退出 + 零写盘 ⇒ 必须 undelivered（任一 undelivered 子因）且 Line 非空。
// 覆盖 interrupted 与 no_write_no_evidence 两条 undelivered 分支。
func TestDeliveryVerdictEdge_InterruptedAlwaysUndelivered(t *testing.T) {
	// 非自然退出（写过盘）⇒ 走 interrupted 分支。
	v := DeliveryVerdictOf("killed", true, 1, 0)
	if v.Verdict != "undelivered" {
		t.Fatalf("非自然退出必须 undelivered，got verdict=%q reason=%q", v.Verdict, v.Reason)
	}
	if v.Line() == "" {
		t.Fatalf("Line() 不得为空：%q", v.Line())
	}
}

func TestDeliveryVerdictEdge_NoWriteNoEvidenceUndelivered(t *testing.T) {
	// 非自然退出 + 零写盘 + 无据 ⇒ 任一 undelivered 子因即可。
	v := DeliveryVerdictOf("killed", false, 0, 2)
	if v.Verdict != "undelivered" {
		t.Fatalf("零写盘+无据+中断必须 undelivered，got verdict=%q reason=%q", v.Verdict, v.Reason)
	}
	if v.Line() == "" {
		t.Fatalf("Line() 不得为空：%q", v.Line())
	}
}

// 边角②：自然退出 + 写盘过 + 无据 0 ⇒ delivered。
func TestDeliveryVerdictEdge_NaturalWroteNoUnsupportedDelivered(t *testing.T) {
	v := DeliveryVerdictOf("natural", true, 0, 0)
	if v.Verdict != "delivered" || v.Reason != "ok" {
		t.Fatalf("自然退出+写过盘+无据0 必须 delivered，got verdict=%q reason=%q", v.Verdict, v.Reason)
	}
}
