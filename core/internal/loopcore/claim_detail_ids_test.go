package loopcore

// claim_detail_ids_test.go —— GAP-20261107-09 的判据（2026-11-07）。
//
// 病灶：判词只报「假回执 1 条」，读它的一方无法定位该改哪一处；
// 实测模型据此把一处引用错误升级成「我全编的、这个环境什么都查不到」，
// 把 19 条真实回执的取证一起作废。
//
// 钉住三件事：
//  ① 判词必须**指名**被驳回的引用 id 与本轮真实可引用的回执 id（都是机器标识，非成员自由文本）；
//  ② 必须明写「只重写这几处 · 其余结论有效 · ✗ 不要整段作废」；
//  ③ 一轮没有任何真实回执时，要直说「无处可依」，而不是留空让人猜。

import (
	"strings"
	"testing"
)

func TestClaimFailureDetailNamesRejectedAndValidIDs(t *testing.T) {
	traces := []Trace{{Round: 1, CallID: "x-aaa11111", Name: "zerg", Result: "rc=0\nGAP-20261106-03"}}
	claims := []Claim{{Text: "我查了缺口账", ReceiptID: "x-99999999", Quote: "rc=0"}}

	chk := VerifyOutputClaims(claims, traces)
	if len(chk.Failed) == 0 {
		t.Fatal("引用了不存在的回执 ⇒ 应判命中失败（假回执）")
	}

	d := ClaimFailureDetail(chk)
	for _, want := range []string{
		"x-99999999", // 被驳回的那一处
		"x-aaa11111", // 真实可引用的回执
		"只重写对不上的那几处", // 最小修正指令
		"✗ 不要整段作废",   // 明确禁止全盘否定
	} {
		if !strings.Contains(d, want) {
			t.Fatalf("判词缺 %q\n实际：%s", want, d)
		}
	}
	// ① 不回显成员自由文本（隐私纪律不变）
	if strings.Contains(d, "我查了缺口账") || strings.Contains(d, "GAP-20261106-03") {
		t.Fatalf("判词回显了成员产出原文（违反低基数纪律）：%s", d)
	}
}

func TestClaimFailureDetailSaysNoReceiptAtAll(t *testing.T) {
	chk := VerifyOutputClaims([]Claim{{Text: "我说我查过", ReceiptID: "1", Quote: "q"}}, nil)
	d := ClaimFailureDetail(chk)
	if !strings.Contains(d, "没有任何") || !strings.Contains(d, "无处可依") {
		t.Fatalf("零回执时应直说无处可依，实际：%s", d)
	}
}
