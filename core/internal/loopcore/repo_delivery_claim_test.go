package loopcore

import (
	"strings"
	"testing"
)

// GAP-20261203-01 第二半 · 落件自报的口径（2026-12-04 落 RED）
//
// 触发第四路的必须是「**完成态动词 + 仓内路径**」这一形，✗ 不是任何提到路径的句子：
// 纯引用（`见 core/x.go:12`）是引证，不是自报 ⇒ 不误杀（口径与 claims_numbers.go 同尺，
// 门里纪律：无客观口径强做 = 造假红）。

// 正例：完成态动词 + 仓内路径 ⇒ 必须咬住
func TestClaimAssertsRepoDelivery_Positive(t *testing.T) {
	root := "/repo"
	s := "已写入 core/internal/loopcore/x.go（+160 行，3 条测试）"
	if !claimsAssertRepoDelivery(s, root) {
		t.Fatalf("正例没咬住（这就是 2026-12-03 lane1 的形态）：%q", s)
	}
}

// 反例①：纯引用（引证，不是自报）⇒ 不许误杀
func TestClaimAssertsRepoDelivery_ReferenceNotKilled(t *testing.T) {
	root := "/repo"
	s := "见 core/internal/loopcore/x.go:12 的注释——那里写的是缺省 300 秒"
	if claimsAssertRepoDelivery(s, root) {
		t.Fatalf("反例①：纯引用被当成落件自报 ⇒ 假红：%q", s)
	}
}

// 反例②：完成态动词但落点在仓外 ⇒ 不算仓内落件自报
func TestClaimAssertsRepoDelivery_OutsideRepoNotKilled(t *testing.T) {
	root := "/repo"
	s := "已写入 " + scratchProbePath + "（探针件）"
	if claimsAssertRepoDelivery(s, root) {
		t.Fatalf("反例②：仓外落点被算成仓内落件自报：%q", s)
	}
}

// 反例③：有动词但没有路径 ⇒ 不猜（false），第四路不靠猜触发
func TestClaimAssertsRepoDelivery_NoPathNoGuess(t *testing.T) {
	root := "/repo"
	s := "已写入并跑通测试，三条都绿了"
	if claimsAssertRepoDelivery(s, root) {
		t.Fatalf("反例③：没有路径就不该判自报：%q", s)
	}
}

// 接线后的两态读数（第四路参与判决时的完整判词形态）
func TestDeliveryFourthViewLineShowsRepoView(t *testing.T) {
	v := DeliveryVerdictOfViews("natural", 3, 0, 0, true)
	if v.Verdict != "undelivered" || v.Reason != "no_repo_delivery" {
		t.Fatalf("第四路没参与：%s/%s", v.Verdict, v.Reason)
	}
	if !strings.Contains(v.Line(), "repo落件=0") {
		t.Errorf("判词里要并列第四路读数，实际：%s", v.Line())
	}
}
