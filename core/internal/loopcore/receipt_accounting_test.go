// receipt_accounting_test.go — 引用校验的**记账面**实测（GAP-20261107-12）。
//
// 三个真问题各钉一格（全部用真实裁决/真实解析，不手搓结果）：
//
//	A. 模型引用的 `x-<hex>` 执行凭据（工具回执正文里内核自打的那一行）必须**能查到回执**
//	   ⇒ 片段命中 = keep，片段对不上 = send_back；✗ 不得判 retract「假回执」。
//	B. 派生为空、硬核失败并进来时，`ValidIDs/FailedIDs` 必须一起补算
//	   ⇒ 判词不得一边说「3 条假回执」、一边说「本轮没有任何真实回执」。
//	C. 模型写**裸文件名**（`atlas_dead.go:664`，照 `zerg code show` 输出抄的）而件确实在仓里
//	   ⇒ 按 basename 唯一命中核行号，✗ 不得判假引用；多义/走查不全 ⇒ 不判（宁漏不误杀）。
package loopcore

import (
	"strings"
	"testing"
)

const execAliasOut = "```\nrc=0\n```\n[EXEC x-22790dc0] 以上结果的凭据；引用 rc / sha256 / 字节数 / hunk 时请原样带上它。"

// ── A. `x-…` 执行凭据可引用 ────────────────────────────────────────────────────

func TestMemberReceipts_ExecIDIsCitable(t *testing.T) {
	traces := []Trace{{CallID: "call_1_1", Name: "zerg", Result: execAliasOut}}

	rs := MemberReceipts(traces)
	ids := make(map[string]bool, len(rs))
	for _, r := range rs {
		ids[r.ID] = true
	}
	if !ids["call_1_1"] {
		t.Fatalf("内核回执 id（call_1_1）必须仍在：%+v", rs)
	}
	if !ids["x-22790dc0"] {
		t.Fatalf("工具回执正文点名的执行凭据（x-22790dc0）必须登记为同一份原文：%+v", rs)
	}

	// 引用执行凭据 + 片段在原文里 ⇒ keep（不是 retract）
	hit := VerifyClaims([]Claim{{Text: "命令 rc=0", ReceiptID: "x-22790dc0", Quote: "rc=0"}}, rs)
	if len(hit) != 1 || hit[0].Verdict != VerdictKeep {
		t.Fatalf("引用真实执行凭据应判 keep，实际 %+v", hit)
	}

	// 片段对不上 ⇒ send_back（无据），仍不是 retract（假回执）
	miss := VerifyClaims([]Claim{{Text: "命令 rc=0", ReceiptID: "x-22790dc0", Quote: "rc=9"}}, rs)
	if len(miss) != 1 || miss[0].Verdict != VerdictSendBack {
		t.Fatalf("片段对不上应判 send_back（无据），实际 %+v", miss)
	}

	// 正文里随便出现的 x- 字样不算凭据（只认 `[EXEC x-…]`）
	noise := MemberReceipts([]Trace{{CallID: "call_2_1", Name: "zerg", Result: "引用 x-deadbeef 只是举例"}})
	if len(noise) != 1 {
		t.Fatalf("非凭据行的 x- 字样不得登记：%+v", noise)
	}
}

// ── B. 合并硬核失败后 ValidIDs/FailedIDs 不许丢 ────────────────────────────────

func TestMergeNumericClaims_KeepsIDBookkeeping(t *testing.T) {
	traces := []Trace{{CallID: "call_1_1", Name: "zerg", Result: execAliasOut}}
	base := VerifyOutputClaims(nil, traces) // 派生为空 ⇒ 提前返回，ValidIDs 过去一直是空
	if base.Declared {
		t.Fatal("用例装置不成立：派生为空时 Declared 应为 false")
	}
	hard := []ClaimVerdictResult{{
		Claim: Claim{Text: "见 不存在.go:1", ReceiptID: ClaimNonexistentPrefix + "不存在.go:1", Quote: "不存在.go:1"},
		// 裁决由真实 VerifyClaims 给出，这里只搬它的结论（同一条闭集）。
		Verdict: VerdictRetract, Reason: "引用指向不存在的回执",
	}}
	merged := mergeNumericClaims(base, hard, traces)
	if len(merged.ValidIDs) == 0 {
		t.Fatalf("★ 并进硬核失败后 ValidIDs 仍为空 ⇒ 判词会说「本轮没有任何真实回执」（实测 27 条被说成 0）")
	}
	if len(merged.FailedIDs) != 1 || !strings.Contains(merged.FailedIDs[0], "不存在.go:1") {
		t.Fatalf("FailedIDs 应点名被驳回的那条，实际 %+v", merged.FailedIDs)
	}
	detail := ClaimFailureDetail(merged)
	if strings.Contains(detail, "没有任何真实回执") {
		t.Fatalf("★ 有回执却报「没有任何真实回执」：%s", detail)
	}
	if !strings.Contains(detail, "call_1_1") {
		t.Fatalf("判词应点名真实可引用的回执 id：%s", detail)
	}
	t.Logf("判词：%s", detail)
}

// ── C. 裸文件名按 basename 唯一命中；多义不判 ──────────────────────────────────

func TestNumericFileRef_BareFileNameResolves(t *testing.T) {
	root := numRootWith(t, map[string]string{
		"core/cmd/zerg/atlas_dead.go": "package main\n\n// 664 行附近的符号\nfunc atlasClassifyRow() {}\n",
	})
	traces := []Trace{zergTrace("9", zergGateCheckCmd, gateCheckOKOut)}

	// 裸文件名 + 行号在范围内 ⇒ 不得判红
	got := VerifyNumericClaims("结论：`atlasClassifyRow` 在 `atlas_dead.go:4`。", traces, root)
	if len(got.HardFailed) != 0 {
		t.Fatalf("★ 裸文件名唯一命中且行号在范围内 ⇒ 不得判红，实际 %+v", got.HardFailed)
	}
	// 裸文件名 + 行号超界 ⇒ 仍判 retract（有牙那一格）
	got = VerifyNumericClaims("结论：`atlasClassifyRow` 在 `atlas_dead.go:999`。", traces, root)
	if len(got.HardFailed) != 1 || got.HardFailed[0].Verdict != VerdictRetract {
		t.Fatalf("★ 行号超界仍须判 retract，实际 %+v", got.HardFailed)
	}
	// 仓里压根没有这一件 ⇒ **revise**（解析不到 · ✗ retract · 2026-11-08 改口径）；也不进硬核。
	if r, ok := numericRefVerdictOf(t, "结论：`无此件.go:1` 已读。", traces, root, "无此件.go:1"); !ok || r.Verdict != VerdictRevise {
		t.Fatalf("★ 件确实不存在 ⇒ 判 revise（解析不到），实际 %+v（ok=%v）", r, ok)
	}
}

func TestNumericFileRef_BareFileNameAmbiguousSkips(t *testing.T) {
	root := numRootWith(t, map[string]string{
		"a/dup.go": "package a\n",
		"b/dup.go": "package b\n",
	})
	traces := []Trace{zergTrace("9", zergGateCheckCmd, gateCheckOKOut)}
	got := VerifyNumericClaims("结论：`dup.go:1` 已读。", traces, root)
	if len(got.HardFailed) != 0 {
		t.Fatalf("★ 同名件多义 ⇒ 判不出来就不猜（不得判假引用），实际 %+v", got.HardFailed)
	}
}
