package task

import "testing"

// TestNewReceiptDefaultsSchemaValid —— P0-1 前半：新建回执 `SchemaValid` 默认 true。
//
// 病灶：`SchemaValid` 是零值 false 的裸 bool，生产代码里**没有任何一处给它赋值**
// （全仓只有测试写过 false）⇒ 任何「收口读 schema_valid」的判断都会把每份回执当不合规。
func TestNewReceiptDefaultsSchemaValid(t *testing.T) {
	r := NewReceipt()
	if !r.SchemaValid {
		t.Fatal("新建回执的 SchemaValid 必须是 true（零值 false 会把每份回执判成结构不合规）")
	}
	// 显式写 false 的路径仍要能表达（校验器判不合规）
	r.SchemaValid = false
	if r.SchemaValid {
		t.Fatal("显式置 false 不该被默认值盖回去")
	}
}

// TestReceiptValidateRequiresDeliverReason —— P0-1 后半：宣称 ok 却没交付、又不给原因 ⇒ 不合规。
//
// 这条堵「表面 done、内里空心」：回执写了、正文也写了，但产物/改动没落地，
// 而 `deliver_fail` 空着 —— 那就等于「没人知道为什么没交」。
func TestReceiptValidateRequiresDeliverReason(t *testing.T) {
	base := func() Receipt {
		r := NewReceipt()
		r.TaskID, r.RunID, r.Caller, r.SubmittedAt = "t1", "r1", "human", "2026-11-21T00:00:00Z"
		r.Model, r.RespModel = "m", "m"
		r.State = "ok"
		r.LastProgressAt, r.LastHeartbeatAt, r.CreatedAt = "x", "x", "x"
		r.Worktree, r.DiffStat, r.LogPath = "wt", "+1-0", "/tmp/log"
		r.AuditSeq, r.AuditHash, r.PrevHash = 1, "h", "p"
		r.IdempotencyKey, r.RequestHash = "k", "rh"
		return r
	}

	// ① ok 但没交付、也没原因 ⇒ 必须报 deliver_fail
	r1 := base()
	if got := r1.Validate(); !containsStr(got, "deliver_fail") {
		t.Fatalf("ok 且未交付且无原因 ⇒ 应报 deliver_fail，实得 %v", got)
	}

	// ② ok 且真交付 ⇒ 不该报
	r2 := base()
	r2.Delivered = true
	if got := r2.Validate(); containsStr(got, "deliver_fail") {
		t.Fatalf("真交付不该报 deliver_fail，实得 %v", got)
	}

	// ③ ok、没交付，但给了原因 ⇒ 合规（如实交代即可）
	r3 := base()
	r3.DeliverFail = "上游超时，产物未落盘"
	if got := r3.Validate(); containsStr(got, "deliver_fail") {
		t.Fatalf("给了原因不该报 deliver_fail，实得 %v", got)
	}

	// ④ 失败态不要求交付原因（失败本身就是交代）
	r4 := base()
	r4.State = "failed"
	if got := r4.Validate(); containsStr(got, "deliver_fail") {
		t.Fatalf("failed 态不该要求 deliver_fail，实得 %v", got)
	}
}

func containsStr(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}
