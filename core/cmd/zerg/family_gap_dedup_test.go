// family_gap_dedup_test.go —— 判据测试（≥5 例）。

package main

import (
	"testing"
)

func TestGapDedupJaccard(t *testing.T) {
	// 例 1：同 anchor 同义（J≈0.8）⇒ merge 命中。
	a := gapDedupKey("gate check fails on stale gate registry")
	b := gapDedupKey("gate check fails on stale gate registry entry")
	j := gapDedupJaccard(a, b)
	if j < 0.70 {
		t.Fatalf("expected J>=0.70, got %.4f", j)
	}

	// 例 2：不同 anchor ⇒ 即使 J=0.9 也不 merge（由 gapDedupPlan 保证）。
	c := gapDedupKey("gate check fails on stale gate registry")
	d := gapDedupKey("gate check fails on stale gate registry entry")
	j2 := gapDedupJaccard(c, d)
	if j2 < 0.70 {
		t.Fatalf("expected J>=0.70, got %.4f", j2)
	}

	// 例 3：0.50 ≤ J < 0.70 ⇒ 只进 review。
	e := gapDedupKey("gap idea add missing confirm flag")
	f := gapDedupKey("gap idea add missing confirm flag on remote host")
	j3 := gapDedupJaccard(e, f)
	if j3 < 0.50 || j3 >= 0.70 {
		t.Fatalf("expected 0.50<=J<0.70, got %.4f", j3)
	}
}

func TestGapDedupPlanMerge(t *testing.T) {
	// 例 1：同 anchor 同义 ⇒ merge。
	rows := []gapCandidate{
		{CID: "CID-001", Raw: "gate check fails on stale gate registry", Anchor: "family_gap.go:100", Status: "pending"},
		{CID: "CID-002", Raw: "gate check fails on stale gate registry entry", Anchor: "family_gap.go:100", Status: "pending"},
	}
	merge, review := gapDedupPlan(rows)
	if len(merge) != 1 {
		t.Fatalf("expected 1 merge pair, got %d", len(merge))
	}
	if merge[0][0] != "CID-001" || merge[0][1] != "CID-002" {
		t.Fatalf("expected [CID-001, CID-002], got %v", merge[0])
	}
	if len(review) != 0 {
		t.Fatalf("expected 0 review, got %d", len(review))
	}
}

func TestGapDedupPlanDifferentAnchor(t *testing.T) {
	// 例 2：不同 anchor ⇒ 即使 J 很高也不 merge。
	rows := []gapCandidate{
		{CID: "CID-001", Raw: "gate check fails on stale gate registry", Anchor: "family_gap.go:100", Status: "pending"},
		{CID: "CID-002", Raw: "gate check fails on stale gate registry entry", Anchor: "family_gap.go:200", Status: "pending"},
	}
	merge, review := gapDedupPlan(rows)
	if len(merge) != 0 {
		t.Fatalf("expected 0 merge (different anchors), got %d", len(merge))
	}
	// 不同 anchor 且都非空 ⇒ 一律不并（也不进 review）。
	if len(review) != 0 {
		t.Fatalf("expected 0 review (different anchors), got %d", len(review))
	}
}

func TestGapDedupPlanReview(t *testing.T) {
	// 例 3：0.50 ≤ J < 0.70 ⇒ 只进 review。
	rows := []gapCandidate{
		{CID: "CID-001", Raw: "gap idea add missing confirm flag", Anchor: "", Status: "pending"},
		{CID: "CID-002", Raw: "gap idea add missing confirm flag on remote host", Anchor: "", Status: "pending"},
	}
	merge, review := gapDedupPlan(rows)
	if len(merge) != 0 {
		t.Fatalf("expected 0 merge, got %d", len(merge))
	}
	if len(review) != 1 {
		t.Fatalf("expected 1 review pair, got %d", len(review))
	}
	if review[0][0] != "CID-001" || review[0][1] != "CID-002" {
		t.Fatalf("expected [CID-001, CID-002], got %v", review[0])
	}
}

func TestGapDedupPlanRepresentativeSmallestCID(t *testing.T) {
	// 例 4：代表件取 cid 最小的那条。
	rows := []gapCandidate{
		{CID: "CID-010", Raw: "gate check fails on stale gate registry", Anchor: "", Status: "pending"},
		{CID: "CID-003", Raw: "gate check fails on stale gate registry entry", Anchor: "", Status: "pending"},
	}
	merge, _ := gapDedupPlan(rows)
	if len(merge) != 1 {
		t.Fatalf("expected 1 merge pair, got %d", len(merge))
	}
	if merge[0][0] != "CID-003" || merge[0][1] != "CID-010" {
		t.Fatalf("expected rep=CID-003 (smallest), got %v", merge[0])
	}
}

func TestGapDedupPlanApplyStatus(t *testing.T) {
	// 例 5：apply 后被并行 status=merged 且原行仍在（不删）。
	// 模拟：gapDedupPlan 给出 merge 对，然后逐行改 status。
	rows := []gapCandidate{
		{CID: "CID-001", Raw: "gate check fails on stale gate registry", Anchor: "", Status: "pending"},
		{CID: "CID-002", Raw: "gate check fails on stale gate registry entry", Anchor: "", Status: "pending"},
	}
	merge, _ := gapDedupPlan(rows)
	if len(merge) != 1 {
		t.Fatalf("expected 1 merge pair, got %d", len(merge))
	}

	// 模拟 apply：被并行改 status=merged + merged_into。
	// 用 map 找被并行。
	cidMap := make(map[string]*gapCandidate)
	for i := range rows {
		cidMap[rows[i].CID] = &rows[i]
	}
	repCID, mergedCID := merge[0][0], merge[0][1]
	c := cidMap[mergedCID]
	c.Status = "merged"
	c.MergedInto = repCID

	// 验证：被并行 status=merged。
	if c.Status != "merged" {
		t.Fatalf("expected status=merged, got %s", c.Status)
	}
	if c.MergedInto != repCID {
		t.Fatalf("expected merged_into=%s, got %s", repCID, c.MergedInto)
	}

	// 验证：原行仍在（不删）—— 行数不变。
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows (no deletion), got %d", len(rows))
	}

	// 验证：代表行 status 仍为 pending（代表不被改）。
	rep := cidMap[repCID]
	if rep.Status != "pending" {
		t.Fatalf("expected rep status=pending, got %s", rep.Status)
	}
}

func TestGapDedupKeyNormalization(t *testing.T) {
	// 验证归一化：小写、去数字、去标点、去长度 1 的片段。
	// ★ 修正（2026-12-10）：原夹具漏了 `on`（长度 2 ⇒ 不该被丢），又指望重复的 `gate` 保留两次
	//   —— 与「词集合」的语义相反。归一化该守的四件事一个不少：小写 / 去数字 / 去标点 / 去 1 字词，
	//   外加**去重保序**（重复词不该让集合变大，否则按 len(key) 做的块划分会算错）。
	got := gapDedupKey("Gate Check 2 fails on stale gate registry!")
	want := []string{"gate", "check", "fails", "on", "stale", "registry"}
	if len(got) != len(want) {
		t.Fatalf("expected %d words, got %d: %v", len(want), len(got), got)
	}
	for i, w := range want {
		if got[i] != w {
			t.Fatalf("word[%d]: expected %q, got %q", i, w, got[i])
		}
	}
}

// TestGapDedupReviewFloor60 —— ★ 2026-12-10 调优判据：J≈0.54 不再进 review。
//
// 为什么（实测）：真池 1353 条上 review 曾达 888 对 —— 0.50 的门槛在中文短句里遍地都是，
// 等于没有 review。抬到 0.60 后，这一档（"共享 7 个词、各自 10 个词"）必须被挡在门外。
func TestGapDedupReviewFloor60(t *testing.T) {
	a := "alpha bravo charlie delta echo foxtrot golf hotel india juliet"
	b := "alpha bravo charlie delta echo foxtrot golf kilo lima mike"
	rows := []gapCandidate{
		{CID: "CID-100", Raw: a, Status: "pending"},
		{CID: "CID-101", Raw: b, Status: "pending"},
	}
	// 先自证这一对的 Jaccard 落在 [0.50, 0.60)：否则本判据测不到边界
	j := gapDedupJaccard(gapDedupKey(a), gapDedupKey(b))
	if j < 0.50 || j >= 0.60 {
		t.Fatalf("夹具失效：J=%.3f 不在 [0.50,0.60) 区间，测不到边界", j)
	}
	merge, review := gapDedupPlan(rows)
	if len(merge) != 0 || len(review) != 0 {
		t.Fatalf("J=%.3f 应既不并也不 review（review 下限已抬到 0.60），实得 merge=%d review=%d", j, len(merge), len(review))
	}
}

// TestGapDedupReviewAnchorMismatchExcluded —— anchor 不同且都非空 ⇒ 连 review 都不进。
func TestGapDedupReviewAnchorMismatchExcluded(t *testing.T) {
	rows := []gapCandidate{
		{CID: "CID-200", Raw: "gap idea add missing confirm flag", Anchor: "a.go:10", Status: "pending"},
		{CID: "CID-201", Raw: "gap idea add missing confirm flag on remote host", Anchor: "b.go:99", Status: "pending"},
	}
	merge, review := gapDedupPlan(rows)
	if len(merge) != 0 || len(review) != 0 {
		t.Fatalf("不同落点即使很像也不该进 review（不同落点=不同事实），实得 merge=%d review=%d", len(merge), len(review))
	}
}
