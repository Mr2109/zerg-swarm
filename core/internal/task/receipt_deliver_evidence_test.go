package task

import "testing"

// 口径（Mr2109 2026-12-05 拍板）：`Delivered=true` 必须有**独立证据**字段 `deliver_evidence`。
//
// 病：收口只要求「没交付必须给原因」（receipt.go:333-336）——模型自报 `Delivered=true`
// 时没有任何证据要求 ⇒ 自报能整条走通（2026-12-03 两路：45+ 次工具全只读、仓内零落件，
// 交付判仍 delivered(ok)）。回执在 ≠ 活干完 ⇒ 自报顶数不成立。
//
// 两态：① 自报交付 + 无证据 ⇒ 必报 `deliver_evidence`（修前 RED）
//
//	② 带证据（落件路径 / unified diff 指纹）⇒ 不报

func TestReceiptValidateRequiresDeliveryEvidence(t *testing.T) {
	base := func() Receipt {
		r := NewReceipt()
		r.TaskID, r.RunID, r.Caller, r.SubmittedAt = "t1", "r1", "human", "2026-12-05T00:00:00Z"
		r.Model, r.RespModel = "m", "m"
		r.State = "ok"
		r.LastProgressAt, r.LastHeartbeatAt, r.CreatedAt = "x", "x", "x"
		r.Worktree, r.DiffStat, r.LogPath = "wt", "+1-0", "/tmp/log"
		r.AuditSeq, r.AuditHash, r.PrevHash = 1, "h", "p"
		r.IdempotencyKey, r.RequestHash = "k", "rh"
		r.Delivered = true
		return r
	}

	// ① 自报交付、无独立证据 ⇒ 必须报
	r1 := base()
	if got := r1.Validate(); !containsStr(got, "deliver_evidence") {
		t.Fatalf("自报交付无证据 ⇒ 应报 deliver_evidence，实得 %v", got)
	}

	// ② 带证据 ⇒ 不报（不许把正常交付打成红）
	r2 := base()
	r2.DeliverEvidence = "core/internal/loopcore/repo_delivery.go"
	if got := r2.Validate(); containsStr(got, "deliver_evidence") {
		t.Errorf("带独立证据不该报，实得 %v", got)
	}

	// ③ 没交付（Delivered=false + 原因）⇒ 按原口径不报 deliver_fail，也不许被新字段误报
	r3 := base()
	r3.Delivered = false
	r3.DeliverFail = "零落件（45+ 次工具全只读）"
	if got := r3.Validate(); containsStr(got, "deliver_fail") || containsStr(got, "deliver_evidence") {
		t.Errorf("未交付+有原因不该报（原口径：无原因才报），实得 %v", got)
	}
}
