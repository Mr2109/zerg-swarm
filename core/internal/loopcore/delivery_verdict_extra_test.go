package loopcore

import "testing"

// ① 写过盘 + 无据=0 ⇒ delivered/ok
func TestDeliveryVerdictDeliveredOK(t *testing.T) {
	v := DeliveryVerdictOf("natural", true, 3, 0)
	if v.Verdict != "delivered" {
		t.Fatalf("①：实测 Verdict=%q，want delivered（Detail=%s）", v.Verdict, v.Detail)
	}
	if v.Reason != "ok" {
		t.Fatalf("①：实测 Reason=%q，want ok", v.Reason)
	}
}

// ② 写过盘 + 无据>0 ⇒ partial/unsupported_claims
func TestDeliveryVerdictPartialUnsupportedClaims(t *testing.T) {
	v := DeliveryVerdictOf("natural", true, 2, 4)
	if v.Verdict != "partial" {
		t.Fatalf("②：实测 Verdict=%q，want partial", v.Verdict)
	}
	if v.Reason != "unsupported_claims" {
		t.Fatalf("②：实测 Reason=%q，want unsupported_claims", v.Reason)
	}
}

// ③ 非自然退出 + 写过盘 ⇒ undelivered/interrupted
func TestDeliveryVerdictUndeliveredInterrupted(t *testing.T) {
	v := DeliveryVerdictOf("max_rounds", true, 1, 0)
	if v.Verdict != "undelivered" {
		t.Fatalf("③：实测 Verdict=%q，want undelivered", v.Verdict)
	}
	if v.Reason != "interrupted" {
		t.Fatalf("③：实测 Reason=%q，want interrupted", v.Reason)
	}
}
