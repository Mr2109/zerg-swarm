// unresolved_ref_revise_test.go —— B③（2026-11-08）：**行引用解析不到** ⇒ revise，✗ retract。
//
// 病灶（实测 chat_20261108_003003_88c0bd）：正文引 `egg_entries.go:116`（裸文件名 + 行号）——
// 件真实存在，只是写法没有目录前缀 ⇒ 旧口径判「假回执 retract」⇒ 整段回答降级。
//
// 新口径（两档分界）：
//
//	· 解析不到（件不存在 / 不是普通件 / 裸文件名无唯一匹配）⇒ **revise**（补引用即可）；
//	· 路径在、行号超出总行数 ⇒ **retract**（件真在、那一行真没有 = 内容对不上）。
//
// ★ 为什么本件不看 `VerifyNumericClaims(...).HardFailed`：硬核只收 retract / send_back
// （`VerifyNumericClaims` 的 switch 逐字如此），revise 是**软档**——按设计不降级。
// 故裁决面直接走真实的 `numericHardClaims` ＋ `VerifyClaims`（同一条腿、同一枚裁决函数）。
package loopcore

import (
	"strings"
	"testing"
)

// numericRefVerdictOf — 取正文里 `ref` 那一处「件:行」的裁决（真实的造主张 ＋ 真实的裁决）。
func numericRefVerdictOf(t *testing.T, content string, traces []Trace, root, ref string) (ClaimVerdictResult, bool) {
	t.Helper()
	claims := numericHardClaims(content, traces, root)
	for _, r := range VerifyClaims(claims, MemberReceipts(traces)) {
		if strings.TrimSpace(r.Claim.Quote) == ref {
			return r, true
		}
	}
	return ClaimVerdictResult{}, false
}

// TestUnresolvedLineRef_ReviseNotRetract —— B③ 主判据：解析不到 ⇒ revise ＋ 可照抄的下一步。
func TestUnresolvedLineRef_ReviseNotRetract(t *testing.T) {
	root := numRootWith(t, map[string]string{"core/real.go": "package core\n"})

	// ① 件根本不存在 ⇒ revise（✗ retract），退回时给 `code find` 的下一步。
	const missing = "core/xxx/不存在.go:12"
	body := "交付：core/xxx/不存在.go:12 已读过。"
	r, ok := numericRefVerdictOf(t, body, nil, root, missing)
	if !ok {
		t.Fatalf("★ 应造出 `%s` 那一条主张（解析不到也要判，只是判 revise）", missing)
	}
	if r.Verdict != VerdictRevise {
		t.Fatalf("★ 解析不到 ⇒ 必须 revise（✗ retract），实际 %s（%s）", r.Verdict, r.Reason)
	}
	if strings.TrimSpace(r.Claim.ReceiptID) != "" {
		t.Fatalf("★ revise 档必须留空回执号，实际 %q", r.Claim.ReceiptID)
	}
	if !strings.Contains(r.Reason, "code find") {
		t.Fatalf("★ B③：判词必须给可照抄的下一步（点名 `code find`），实际 %q", r.Reason)
	}
	if strings.Contains(r.Reason, "撤回") {
		t.Fatalf("★ 解析不到不是假回执（✗ 判 retract），判词不许要求撤回：%q", r.Reason)
	}
	// 负控：硬核里**不许**出现 retract（否则照样降级）。
	if hard := VerifyNumericClaims(body, nil, root).HardFailed; len(hard) != 0 {
		t.Fatalf("★ 解析不到不得进硬核（实际 %+v）", hard)
	}

	// ② 裸文件名 + 行号（实测形态 `egg_entries.go:116`），仓里有唯一同名件 ⇒ 按那一件核，
	//    行号在范围内 ⇒ 不判（证明「裸名」本身不是错）。
	root2 := numRootWith(t, map[string]string{"core/egg_entries.go": "package core\n\nvar X = 1\n"})
	if r2, ok := numericRefVerdictOf(t, "见 `egg_entries.go:3`。", nil, root2, "egg_entries.go:3"); ok {
		t.Fatalf("★ 裸文件名能唯一解析且行号在范围内 ⇒ 不该判红，实际 %+v", r2)
	}
	// ③ 对照：路径在、行号超出总行数 ⇒ 仍 retract（内容对不上才是假引用）。
	root3 := numRootWith(t, map[string]string{"core/x/y.go": "package x\n\nfunc A() {}\n"}) // 3 行
	r3, ok := numericRefVerdictOf(t, "见 core/x/y.go:999999 的函数体。", nil, root3, "core/x/y.go:999999")
	if !ok || r3.Verdict != VerdictRetract {
		t.Fatalf("★ 路径在、行号越界 ⇒ 必须仍判 retract，实际 %+v（ok=%v）", r3, ok)
	}
}

// TestUnresolvedLineRef_SiblingRepoPathShowsInHint — B③ 的示例要与真实入口一致（`code find`，✗ 空话）。
func TestUnresolvedLineRef_BareNameWithNoMatchGoesRevise(t *testing.T) {
	root := numRootWith(t, map[string]string{"core/real.go": "package core\n"})
	// 裸文件名、仓里没有同名件 ⇒ 解析不到 ⇒ revise。
	const ref = "definitely_absent_probe.go:7"
	r, ok := numericRefVerdictOf(t, "我已读了 "+ref+"。", nil, root, ref)
	if !ok || r.Verdict != VerdictRevise {
		t.Fatalf("★ 裸文件名找不到唯一匹配 ⇒ revise，实际 %+v（ok=%v）", r, ok)
	}
	if !strings.Contains(r.Reason, "<仓内相对路径>:<行>") {
		t.Fatalf("★ 下一步应点名重交形态 `<仓内相对路径>:<行>`，实际 %q", r.Reason)
	}
}
