// plan_review_test.go —— T6b 审查闸的判据件。
//
// 六格 + 一格负控：
//
//	① reject / need_more / unparsed 三态都拒（白卷必须能被表达，✗ 落成 approve）
//	② approve + 输入摘要对得上 ⇒ 放行
//	③ approve 但喂料件已被改 ⇒ 拒（审查作废）
//	④ require_review 声明了却没审查件 ⇒ 拒；没声明且没件 ⇒ 放行（老件行为不变）
//	⑤ verdict 不在闭集 ⇒ 拒（✗ 猜它想说什么）
//	⑥ 负控：approve 但没给理由 ⇒ 拒（同意也要能追溯）
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func reviewSetup(t *testing.T) (planID, revision, feedPath string) {
	t.Helper()
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	planID, revision = "PLAN-t6b0001", "r1"
	feedPath = filepath.Join(t.TempDir(), "review-input.md")
	if err := os.WriteFile(feedPath, []byte("# 喂料件\n- 步 1\n"), 0o644); err != nil {
		t.Fatalf("落喂料件失败：%v", err)
	}
	return
}

func reviewWrite(t *testing.T, planID, revision string, r planReview) {
	t.Helper()
	dir := filepath.Dir(planReviewPath(planID, revision))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("建目录失败：%v", err)
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	if err := os.WriteFile(planReviewPath(planID, revision), b, 0o644); err != nil {
		t.Fatalf("落审查件失败：%v", err)
	}
}

func goodReview(feedPath string) planReview {
	b, _ := os.ReadFile(feedPath)
	return planReview{
		PlanID: "PLAN-t6b0001", Revision: "r1", Verdict: planReviewApprove,
		Reasons:   []string{"步 2 的产物摘要与盘上现算一致"},
		InputPath: feedPath, InputDigest: planSHA256Of(b),
		ReviewerSession: "chat_x", ReviewerModel: "example-35b-v2",
	}
}

// ① 三态都拒。
func TestPlanReview_NonApproveRejected(t *testing.T) {
	for _, v := range []string{planReviewReject, planReviewNeedMore, planReviewUnparsed} {
		planID, rev, feed := reviewSetup(t)
		r := goodReview(feed)
		r.Verdict = v
		reviewWrite(t, planID, rev, r)
		why, rc := planReviewGate(planID, rev, false)
		if why == "" {
			t.Fatalf("verdict=%s 竟然放行", v)
		}
		if rc != exitUsage {
			t.Fatalf("verdict=%s 的退码 = %d，期望 %d", v, rc, exitUsage)
		}
	}
}

// ② approve + 摘要一致 ⇒ 放行。
func TestPlanReview_ApprovePasses(t *testing.T) {
	planID, rev, feed := reviewSetup(t)
	reviewWrite(t, planID, rev, goodReview(feed))
	if why, rc := planReviewGate(planID, rev, false); why != "" || rc != exitOK {
		t.Fatalf("合法审查被拒：%s（rc=%d）", why, rc)
	}
}

// ③ 喂料件被改 ⇒ 审查作废。
func TestPlanReview_FeedChangedVoids(t *testing.T) {
	planID, rev, feed := reviewSetup(t)
	reviewWrite(t, planID, rev, goodReview(feed))
	if err := os.WriteFile(feed, []byte("# 喂料件\n- 步 1 被改过\n"), 0o644); err != nil {
		t.Fatalf("改喂料件失败：%v", err)
	}
	why, _ := planReviewGate(planID, rev, false)
	if why == "" {
		t.Fatal("喂料件变了却照样放行 —— 旧审查过新计划")
	}
}

// ④ require_review 无件 ⇒ 拒；无声明无件 ⇒ 放行。
func TestPlanReview_RequireReview(t *testing.T) {
	planID, rev, _ := reviewSetup(t)
	if why, _ := planReviewGate(planID, rev, true); why == "" {
		t.Fatal("声明了 require_review 却没审查件，竟然放行")
	}
	if why, rc := planReviewGate(planID, rev, false); why != "" || rc != exitOK {
		t.Fatalf("老件（没声明审查）不该被拦：%s", why)
	}
}

// ⑤ 闭集外的 verdict ⇒ 拒。
func TestPlanReview_UnknownVerdict(t *testing.T) {
	planID, rev, feed := reviewSetup(t)
	r := goodReview(feed)
	r.Verdict = "looks_good"
	reviewWrite(t, planID, rev, r)
	if why, _ := planReviewGate(planID, rev, false); why == "" {
		t.Fatal("闭集外的 verdict 竟然放行")
	}
}

// ⑥ 负控：approve 无理由 ⇒ 拒。
func TestPlanReview_ApproveWithoutReason(t *testing.T) {
	planID, rev, feed := reviewSetup(t)
	r := goodReview(feed)
	r.Reasons = nil
	reviewWrite(t, planID, rev, r)
	if why, _ := planReviewGate(planID, rev, false); why == "" {
		t.Fatal("approve 没给理由却放行 ⇒ 无法追溯")
	}
}
