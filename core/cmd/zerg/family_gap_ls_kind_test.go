// family_gap_ls_kind_test.go —— `gap ls --kind`（**归类桶**）的机检（2026-11-05 · 本枚）。
//
// 病（修前 · 现读）：`--kind` 在旗标注册表里（`main.go` 的值旗标），解析器照收，实现件**一个字节不读**
// ⇒ 四种取值返回**同一批**。本件把「读数真的分了桶」钉成判据：
//
//	正控 ① 四桶**两两不交**：任两条 `--kind <值> --all --json id` 的 id 集合不相交；
//	正控 ② **至少两桶不同**（否则「分了桶」与「没分桶」在机器面不可分 —— 修前的病态即「四桶全同」）；
//	正控 ③ **并集 = 全集**：四桶条数之和 == `gap ls --all --json id` 的条数（兜底桶 `未分类` 的由来）；
//	正控 ④ `meta.query.kind` 回显真读到的那个值（「带 / 不带 kind」读数可分辨）；
//	负控 ① `--kind 部分` ⇒ 用法错 2 且判词指路 `--solved-kind 部分`（第五值不在四桶里 · ✗ 静默并桶）；
//	负控 ② `--kind 不存在` / 裸给空值 ⇒ 用法错 2（✗ 当「不过滤」）。
//
// 落点：`package main` + 直调真实命令树（`RunForTest`）；夹具/助手件复用同包
// `family_gap_ls_meta_test.go`（`gapLsMetaWriteLedger` / `gapLsMetaRun` / `gapLsMetaOf` /
// `gapLsMetaStr`）与 `family_gap_ls_report_test.go`（`gapLsReportItems` / `gapLsReportRowStr`）—— 不另抄第二套。
package main

import (
	"sort"
	"strings"
	"testing"
)

// gapKindFixtureRec —— 一条合法账行（闭集取值齐 ⇒ 不触账内越界自查；`solved_kind` 可不给 = 老行）。
func gapKindFixtureRec(id, state, solvedKind string) map[string]any {
	r := map[string]any{
		"id": id, "fp": "fp-" + id, "symptom": "夹具症状（只读对拍）", "handmade": "夹具",
		"impact": "命令面", "prio": "P1", "state": state,
		"want_family": "gap", "want_action": "ls", "repro_cmd": "zerg gap ls",
		"verify_cmd": "zerg gap ls", "found_at": "2026-10-01T00:00:00+08:00",
		"unit": "core/cmd/zerg",
	}
	if solvedKind != "" {
		r["solved_kind"] = solvedKind
	}
	return r
}

// gapKindIDs —— 跑一次 `gap ls …` 取 id 集合（rc≠0 ⇒ 空集 + 调用方自己判 rc）。
func gapKindIDs(t *testing.T, argv ...string) (int, []string, string, string) {
	t.Helper()
	rc, out, errb := gapLsMetaRun(t, argv...)
	if rc != 0 {
		return rc, nil, out, errb
	}
	items := gapLsReportItems(t, out)
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, gapLsReportRowStr(t, it, "id"))
	}
	sort.Strings(ids)
	return rc, ids, out, errb
}

// gapKindFixture —— 八条：三值各一 · `部分` 一 · 无格已解一 · 不做一 · 未闭二。
// 期望桶：实现 1 / 销案 1 / 前提不成立 1 / 未分类 5（未闭二 ＋ `部分` ＋ 无格 ＋ 不做）。
func gapKindFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	t.Setenv(gapViewEnv, "0") // 只测全读档：投影面是另一条加速轴（本件的判据与它无关）
	recs := []map[string]any{
		gapKindFixtureRec("GAP-KIND-01", gapStOpen, ""),                     // 未闭 ⇒ 未分类
		gapKindFixtureRec("GAP-KIND-02", gapStOpen, ""),                     // 未闭 ⇒ 未分类
		gapKindFixtureRec("GAP-KIND-03", gapStSolved, "实现"),                 // 实现
		gapKindFixtureRec("GAP-KIND-04", gapStSolved, "销案"),                 // 销案
		gapKindFixtureRec("GAP-KIND-05", gapStSolved, "前提不成立"),              // 前提不成立
		gapKindFixtureRec("GAP-KIND-06", gapStSolved, gapSolvedKindPartial), // 部分 ⇒ 兜底 未分类
		gapKindFixtureRec("GAP-KIND-07", gapStSolved, ""),                   // 老行无格 ⇒ 未分类
		gapKindFixtureRec("GAP-KIND-08", gapStWontDo, "实现"),                 // 非已解（残留值不读）⇒ 未分类
	}
	return gapLsMetaWriteLedger(t, dir, recs)
}

// TestGapLsKindBucketsPartitionEveryRow —— 四桶两两不交 · 至少两桶不同 · 并集 = 全集。
func TestGapLsKindBucketsPartitionEveryRow(t *testing.T) {
	gapKindFixture(t)

	rc, all, _, errb := gapKindIDs(t, "gap", "ls", "--all", "--json", "id")
	if rc != 0 {
		t.Fatalf("全集基线要 rc=0，得到 %d · stderr=%q", rc, errb)
	}
	if len(all) != 8 {
		t.Fatalf("夹具全集要 8 条，得到 %d", len(all))
	}

	want := map[string]int{gapKindImpl: 1, gapKindDismiss: 1, gapKindPremise: 1, gapSolvedKindUnclassified: 5}
	sum, sets := 0, map[string][]string{}
	for _, k := range gapKindBuckets {
		rc, ids, _, errb := gapKindIDs(t, "gap", "ls", "--all", "--kind", k, "--json", "id")
		if rc != 0 {
			t.Fatalf("`--kind %s` 要 rc=0，得到 %d · stderr=%q", k, rc, errb)
		}
		if len(ids) != want[k] {
			t.Errorf("`--kind %s` 要 %d 条，得到 %d（ids=%v）", k, want[k], len(ids), ids)
		}
		sets[k] = ids
		sum += len(ids)
	}
	// ③ 并集 = 全集
	if sum != len(all) {
		t.Errorf("四桶条数之和要等于全集 %d，得到 %d（桶：%v）", len(all), sum, sets)
	}
	// ① 两两不交 ＋ ② 至少两桶不同（两两不交且总数守恒 ⇒ 不相交已足；这里再钉「不全同」）
	diff := 0
	for i := 0; i < len(gapKindBuckets); i++ {
		for j := i + 1; j < len(gapKindBuckets); j++ {
			a, b := sets[gapKindBuckets[i]], sets[gapKindBuckets[j]]
			if strings.Join(a, ",") != strings.Join(b, ",") {
				diff++
			}
			for _, id := range a {
				for _, jd := range b {
					if id == jd {
						t.Errorf("桶 %q 与 %q 有交集：%s", gapKindBuckets[i], gapKindBuckets[j], id)
					}
				}
			}
		}
	}
	if diff == 0 {
		t.Errorf("四桶返回值全同（= 修前的病态：`--kind` 未被读）")
	}
	// ④ meta.query 回显（`query` 是**嵌套对象** ⇒ 按格取；✗ 不当字符串读 —— 那是空串，会假红）
	_, _, out, _ := gapKindIDs(t, "gap", "ls", "--all", "--kind", gapKindImpl, "--json", "id")
	q, ok := gapLsMetaOf(t, out)["query"].(map[string]any)
	if !ok {
		t.Fatalf("meta.query 要出嵌套对象，得到 %v", gapLsMetaOf(t, out)["query"])
	}
	if got, _ := q["kind"].(string); got != gapKindImpl {
		t.Errorf("meta.query.kind 要回显 %q，得到 %v", gapKindImpl, q)
	}
}

// TestGapLsKindDefaultOpenView —— 缺省未闭档下也只有 `未分类` 有货（未闭行没有 solved_kind）。
func TestGapLsKindDefaultOpenView(t *testing.T) {
	gapKindFixture(t)
	rc, ids, _, errb := gapKindIDs(t, "gap", "ls", "--kind", gapSolvedKindUnclassified, "--json", "id")
	if rc != 0 || len(ids) != 2 {
		t.Fatalf("缺省未闭档 `--kind 未分类` 要 rc=0 且 2 条，得到 rc=%d n=%d · %v · stderr=%q",
			rc, len(ids), ids, errb)
	}
	if rc, _, _, _ := gapKindIDs(t, "gap", "ls", "--kind", gapKindImpl, "--json", "id"); rc != 1 {
		t.Errorf("缺省未闭档 `--kind 实现` 要零命中 rc=1（未闭行没有 `实现`），得到 %d", rc)
	}
}

// TestGapLsKindRejectsBadValue —— 负控：`部分` / 闭集外 / 空值 ⇒ 用法错 2（✗ 静默当不过滤）。
func TestGapLsKindRejectsBadValue(t *testing.T) {
	gapKindFixture(t)
	cases := []struct {
		argv  []string
		hint  string
		label string
	}{
		{[]string{"gap", "ls", "--all", "--kind", gapSolvedKindPartial, "--json", "id"}, "--solved-kind", "部分"},
		{[]string{"gap", "ls", "--all", "--kind", "不存在", "--json", "id"}, "不在闭集里", "闭集外"},
		{[]string{"gap", "ls", "--all", "--kind", "", "--json", "id"}, "要给一个值", "空值"},
	}
	for _, c := range cases {
		rc, _, _, errb := gapKindIDs(t, c.argv...)
		if rc != exitUsage {
			t.Errorf("%s：要出场 2，得到 %d · stderr=%q", c.label, rc, errb)
		}
		if !strings.Contains(errb, c.hint) {
			t.Errorf("%s：判词要含 %q，得到 %q", c.label, c.hint, errb)
		}
	}
}
