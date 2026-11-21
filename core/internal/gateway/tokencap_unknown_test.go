package gateway

import "testing"

// TestApplyTokenBudgetSkipsClampWhenTokensUnknown —— P0-13（A 案口径）。
//
// 病灶：`in.CtxWindow <= 0`（卵没声明上下文）时，`DynamicMaxTokens` 借用默认窗 32768 算出
// 「剩余额度」，拿这个**猜出来的数**去钳调用方的 `max_tokens` ⇒ 本来够用的请求被压到很小，
// 表现为「上限莫名其妙很低、正文被截」。
//
// 口径（Mr2109 2026-11-21 拍「按推荐」）：token 数拿不准 ⇒ **跳过动态钳位**；
// 但 `avail <= 0 ⇒ 拒发`（fail-closed）**一字不改** —— 拒发跟「上下文是否真超」有关，与钳位是两件事。
func TestApplyTokenBudgetSkipsClampWhenTokensUnknown(t *testing.T) {
	body := []byte(`{"model":"m","messages":[{"role":"user","content":"hi"}],"max_tokens":8000}`)

	// ① 上下文未声明（CtxWindow=0）⇒ 不算动态额度：调用方的 8000 原样保留
	res := ApplyTokenBudget(TokenBudgetInput{
		Model:       "unknown-ctx-model",
		ForwardBody: body,
		CtxWindow:   0, // 关键：没有声明
		Cap:         16384,
	})
	if res.Limit.Value != 8000 {
		t.Fatalf("token 数未知时不许拿猜测值钳位：期望 8000，实得 %d（source=%s）", res.Limit.Value, res.Limit.Source)
	}
	if res.Limit.Clamped {
		t.Fatalf("token 数未知时不该报「钳位」：%+v", res.Limit)
	}

	// ② 上下文已知、且大到用不完 ⇒ 同样原样保留（对照，防我把已知路径也改坏）
	res2 := ApplyTokenBudget(TokenBudgetInput{
		Model:       "known-ctx-model",
		ForwardBody: body,
		CtxWindow:   262144,
		Cap:         16384,
	})
	if res2.Limit.Value != 8000 {
		t.Fatalf("已知大头寸下也应原样 8000，实得 %d", res2.Limit.Value)
	}
}
