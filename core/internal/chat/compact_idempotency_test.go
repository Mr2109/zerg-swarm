package chat

import (
	"context"
	"strings"
	"testing"
)

// TestCompactStructuralIdempotency —— J6：同一输入两次压缩，**结构一致**（不比字节）。
//
// 为什么不是字节级：摘要由模型生成，非确定性 ⇒ 逐字节 sha 会假红（这也是把旧
// wantProductSHA 判据换掉的原因）。结构量能守住的才是真不变量：
//
//	· 活动条数相同          · 角色序列相同        · 被压条数相同
//	· 摘要都在、且摘要正文一致（本用例注入确定性摘要器）
func TestCompactStructuralIdempotency(t *testing.T) {
	st, _ := newCompactStore(t)
	ctx := context.Background()

	seed := func(title string) (string, []*Message) {
		se, err := st.CreateSession("gemma-12B", "desktop", "", title)
		if err != nil {
			t.Fatal(err)
		}
		compactSeed(t, st, se.ID, 30, strings.Repeat("测", 300))
		return se.ID, compactActive(t, st, se.ID)
	}

	idA, msgsA := seed("幂等 A")
	idB, msgsB := seed("幂等 B")

	sum := func(context.Context, []map[string]any) (string, error) { return "幂等摘要正文", nil }
	didA, errA := st.MaybeCompact(ctx, idA, "gemma-12B", msgsA, nil, sum, false)
	didB, errB := st.MaybeCompact(ctx, idB, "gemma-12B", msgsB, nil, sum, false)
	if errA != nil || errB != nil || !didA || !didB {
		t.Fatalf("两跑都应压缩成功：did=%v/%v err=%v/%v", didA, didB, errA, errB)
	}

	actA := compactActive(t, st, idA)
	actB := compactActive(t, st, idB)
	if len(actA) != len(actB) {
		t.Fatalf("活动条数不一致：%d vs %d", len(actA), len(actB))
	}
	for i := 0; i < len(actA); i++ {
		if actA[i].Role != actB[i].Role {
			t.Fatalf("第 %d 条角色不一致：%q vs %q", i, actA[i].Role, actB[i].Role)
		}
	}

	sumA := compactFindSummary(t, st, idA)
	sumB := compactFindSummary(t, st, idB)
	if sumA == nil || sumB == nil {
		t.Fatal("两跑都应有摘要消息")
	}
	// 摘要里的「(可搜回:session_search(session_id=…))」含会话 id，天然不同 ⇒ 只比正文段。
	body := func(s string) string {
		if i := strings.Index(s, "(可搜回"); i >= 0 {
			return s[:i]
		}
		return s
	}
	if body(sumA.Content) != body(sumB.Content) {
		t.Errorf("摘要正文不一致：%q vs %q", body(sumA.Content), body(sumB.Content))
	}
	t.Logf("✓ 结构幂等：活动 %d 条 · 角色序列一致 · 摘要正文一致", len(actA))
}
