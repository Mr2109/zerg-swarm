// family_gap_ls_counts_test.go —— `gap ls` 的**首行汇总**与两条读数档（`--count-only` / `--summary`）
// 的机检 · 缺口 D24（edge-node 实测：`gap ls --all` 实吐 1,387,xxx 字节，读方只回前 8000 字符 ⇒
// 总数与分布全在窗口外，用户既拿不到总数、也收不窄）。
//
// 判据（三格 · 正控/负控都在同一跑里）：
//
//	① 全量档：`--all` 也吃一页硬顶（201 条 ⇒ 首行逐字 `账内 201 条 · 命中 201 条（本次显示前 200 条 ·
//	   已裁 1 条，**这不是全集**）`），且**首行**就是汇总、明细只 200 行、stderr 给可照抄的收窄命令。
//	② 收窄档：≤ 一页 ⇒ 首行 `（本次显示 N 条）`（不带「已裁」）；零命中 ⇒ 1（「没有」不是绿）。
//	③ 读数档：`--count-only` 人面**一行业**、`--json` ⇒ `{total,matched,shown}` 三枚数与表格档同源；
//	   `--summary` 按状态/归类桶给分布（不列条目）· 两档互斥 ⇒ 2 · 别族真给 ⇒ 未知旗标 2。
package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

// gapLsCountsFirstLine —— 人面输出的第一行（D24 的判据点：汇总必须在首行）。
func gapLsCountsFirstLine(out string) string {
	return strings.SplitN(out, "\n", 2)[0]
}

// gapLsCountsNonEmpty —— 非空行（判「只回一行业」）。
func gapLsCountsNonEmpty(out string) []string {
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	return lines
}

// TestGapLsCountsFirstLineOnFullPage —— ① 全量档：--all 收口到一页 + 首行汇总 + 指路命令。
func TestGapLsCountsFirstLineOnFullPage(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	const unit = "core/cmd/zerg"
	full := gapLsRowCap + 1
	gapLsMetaWriteLedger(t, dir, gapLsReportFixture(full, unit))

	rc, out, errb := gapLsMetaRun(t, "gap", "ls", "--all")
	if rc != 0 {
		t.Fatalf("全量档要 rc=0，得到 %d · stderr=%q", rc, errb)
	}
	want := "账内 201 条 · 命中 201 条（本次显示前 200 条 · 已裁 1 条，**这不是全集**）"
	if got := gapLsCountsFirstLine(out); got != want {
		t.Fatalf("首行汇总不对：\n要 %q\n得 %q", want, got)
	}
	// ★ 一页硬顶：明细行 = 200（表头 + 200 行 + 分栏/汇总行 ⇒ 远小于 201 条明细）。
	if n := strings.Count(out, "\n  GAP-"); n != gapLsRowCap {
		t.Errorf("`--all` 要收口到 %d 条明细，得到 %d", gapLsRowCap, n)
	}
	// ★ 截断提示要给**可照抄**的收窄命令（D24 ④）。
	for _, cmd := range []string{"gap ls --all --count-only", "gap ls --all --summary", "gap ls --all --kind", "gap ls --all --limit"} {
		if !strings.Contains(errb, cmd) {
			t.Errorf("截断提示缺可照抄命令 %q · stderr=%q", cmd, errb)
		}
	}
}

// TestGapLsCountsNarrowedAndZero —— ② 收窄档：不裁 ⇒ 首行无「已裁」；零命中 ⇒ 1。
func TestGapLsCountsNarrowedAndZero(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	gapLsMetaWriteLedger(t, dir, gapLsReportFixture(3, "core/cmd/zerg"))

	rc, out, errb := gapLsMetaRun(t, "gap", "ls", "--unit", "core/cmd/zerg")
	if rc != 0 {
		t.Fatalf("收窄档要 rc=0，得到 %d · stderr=%q", rc, errb)
	}
	want := "账内 3 条 · 命中 3 条（本次显示 3 条 · 缺省只看未闭；全量加 `--all`）"
	if got := gapLsCountsFirstLine(out); got != want {
		t.Fatalf("收窄档首行不对：\n要 %q\n得 %q", want, got)
	}
	if strings.Contains(gapLsCountsFirstLine(out), "已裁") {
		t.Errorf("未截断的首行不许写「已裁」：%q", gapLsCountsFirstLine(out))
	}
	// 缺省未闭档：既有的两句范围自报必须还在（逐字断言 —— 不许被汇总行挤掉）。
	rc, out, errb = gapLsMetaRun(t, "gap", "ls")
	if rc != 0 {
		t.Fatalf("缺省档要 rc=0，得到 %d · stderr=%q", rc, errb)
	}
	first := gapLsCountsFirstLine(out)
	if !strings.Contains(first, "缺省只看未闭") || !strings.Contains(first, "全量加 `--all`") {
		t.Errorf("缺省档首行丢了范围自报：%q", first)
	}
	if !strings.HasPrefix(first, "账内 3 条 · 命中 3 条（") {
		t.Errorf("缺省档首行不是汇总：%q", first)
	}

	// 零命中：先给汇总（0 也是数），退码 1。
	rc, out, errb = gapLsMetaRun(t, "gap", "ls", "--unit", "没这个件")
	if rc != 1 {
		t.Fatalf("零命中要 rc=1，得到 %d · stderr=%q", rc, errb)
	}
	if got := gapLsCountsFirstLine(out); !strings.HasPrefix(got, "账内 3 条 · 命中 0 条（本次显示 0 条") {
		t.Errorf("零命中首行要仍给汇总，得到 %q", got)
	}
}

// TestGapLsCountsCountOnlyAndSummary —— ③ 两条读数档：一行/一屏 · 与表格档同源 · 互斥 · 别族不静默吞。
func TestGapLsCountsCountOnlyAndSummary(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	const unit = "core/cmd/zerg"
	gapLsMetaWriteLedger(t, dir, gapLsReportFixture(gapLsRowCap+1, unit))

	// ── `--count-only` 人面：**一行业**（首行即汇总 · 不列条目）──
	rc, out, errb := gapLsMetaRun(t, "gap", "ls", "--all", "--count-only")
	if rc != 0 {
		t.Fatalf("--count-only 要 rc=0，得到 %d · stderr=%q", rc, errb)
	}
	lines := gapLsCountsNonEmpty(out)
	if len(lines) != 1 {
		t.Fatalf("--count-only 只许一行业，得到 %d 行：%q", len(lines), out)
	}
	if want := "账内 201 条 · 命中 201 条（只报总数，不列条目）"; lines[0] != want {
		t.Fatalf("--count-only 汇总不对：\n要 %q\n得 %q", want, lines[0])
	}

	// ── `--count-only --json`：`{total,matched,shown}` 三枚数与表格档首行同源 ──
	rc, out, errb = gapLsMetaRun(t, "gap", "ls", "--all", "--count-only", "--json")
	if rc != 0 {
		t.Fatalf("--count-only --json 要 rc=0，得到 %d · stderr=%q", rc, errb)
	}
	var c struct{ Total, Matched, Shown int }
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &c); err != nil {
		t.Fatalf("--count-only --json 不是一行对象：%v · %q", err, out)
	}
	if c.Total != 201 || c.Matched != 201 || c.Shown != gapLsRowCap {
		t.Fatalf("--count-only --json 三枚数不对：%+v（要 201/201/200）", c)
	}

	// ── `--summary` 人面：首行汇总 + 状态/归类桶两行（不列条目）──
	rc, out, errb = gapLsMetaRun(t, "gap", "ls", "--all", "--summary")
	if rc != 0 {
		t.Fatalf("--summary 要 rc=0，得到 %d · stderr=%q", rc, errb)
	}
	lines = gapLsCountsNonEmpty(out)
	if len(lines) != 3 {
		t.Fatalf("--summary 要三行（汇总 + 两维分布），得到 %d 行：%q", len(lines), out)
	}
	if want := "账内 201 条 · 命中 201 条（只给分布，不列条目）"; lines[0] != want {
		t.Fatalf("--summary 首行不对：\n要 %q\n得 %q", want, lines[0])
	}
	if want := "  按状态：仍缺 201 · 已解 0 · 不做 0"; lines[1] != want {
		t.Fatalf("--summary 状态分布不对：\n要 %q\n得 %q", want, lines[1])
	}
	if want := "  按归类桶：未分类 201"; lines[2] != want {
		t.Fatalf("--summary 归类桶分布不对：\n要 %q\n得 %q", want, lines[2])
	}

	// ── `--summary --json`：两维分布合计 == matched（分布不是抽样）──
	rc, out, errb = gapLsMetaRun(t, "gap", "ls", "--all", "--summary", "--json")
	if rc != 0 {
		t.Fatalf("--summary --json 要 rc=0，得到 %d · stderr=%q", rc, errb)
	}
	var s struct {
		Total   int            `json:"total"`
		Matched int            `json:"matched"`
		Shown   int            `json:"shown"`
		ByState map[string]int `json:"by_state"`
		ByKind  map[string]int `json:"by_kind"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &s); err != nil {
		t.Fatalf("--summary --json 不是一行对象：%v · %q", err, out)
	}
	sum := func(m map[string]int) int {
		n := 0
		for _, v := range m {
			n += v
		}
		return n
	}
	if sum(s.ByState) != s.Matched || sum(s.ByKind) != s.Matched {
		t.Fatalf("分布合计要 == matched：state=%d kind=%d matched=%d", sum(s.ByState), sum(s.ByKind), s.Matched)
	}
	// 闭集键都给（零也给）⇒ 读方不必猜「缺键 = 0」。
	for _, k := range gapStateClosed {
		if _, ok := s.ByState[k]; !ok {
			t.Errorf("by_state 缺闭集键 %q（零也要出）", k)
		}
	}
	for _, k := range gapKindBuckets {
		if _, ok := s.ByKind[k]; !ok {
			t.Errorf("by_kind 缺闭集键 %q（零也要出）", k)
		}
	}

	// ── 负控：两档互斥（两种意图，✗ 静默取其一）──
	rc, out, errb = gapLsMetaRun(t, "gap", "ls", "--all", "--count-only", "--summary")
	if rc != exitUsage {
		t.Fatalf("两档同给要 rc=2，得到 %d · out=%q", rc, out)
	}
	if out != "" {
		t.Errorf("用法错 stdout 要 0 字节，得到 %q", out)
	}
	if !strings.Contains(errb, "不许同给") {
		t.Errorf("互斥判词缺失：%q", errb)
	}

	// ── 负控：别族真给 ⇒ 未知旗标 2（解析面上户口 ≠ 全族可静默吞）──
	rc, _, errb = gapLsMetaRun(t, "gap", "show", "GAP-20260101-1", "--count-only")
	if rc != exitUsage || !strings.Contains(errb, "未知旗标") {
		t.Fatalf("别族给 --count-only 要 rc=2 未知旗标，得到 rc=%d · stderr=%q", rc, errb)
	}
}

// ── 真分布（`--summary` 三格必出）· 缺口「gap ls --summary 没有分状态计数」（2026-11-06）────────
//
// 病（对话面实测 · P75）：`gap ls --summary` 输出逐字「按状态：无」「按归类桶：无」＋ 退码 1 ——
// 缺省未闭档把分布压成 0 命中 ⇒ 分状态计数等于没有。判据四格：
//
//	① 三格计数与总和对得上（用现账的形状：0 仍缺 + 1533 已解 + 68 不做 = 1601）
//	② 仍缺 0 不是失败 ⇒ rc=0（含 --count-only 筛空）
//	③ 账读不到 ⇒ rc=8（fail-closed 不动 · stdout 0 字节）
//	④ `--summary` 与其他旗标并用不冲突（--all/--state/--prio/--unit/--kind 逐一真跑）

// gapLsSummaryStateRecs —— 按状态配额造账行（其余闭集格取合法缺省 ⇒ 不触「账内越界」自查）。
func gapLsSummaryStateRecs(state string, n, base int) []map[string]any {
	recs := make([]map[string]any, 0, n)
	for i := 0; i < n; i++ {
		r := gapLsMetaFixtureRec("GAP-20261106-"+strconv.Itoa(base+i), "core/cmd/zerg")
		r["state"] = state
		recs = append(recs, r)
	}
	return recs
}

// gapLsSummarySlice —— 取 `--summary` 人面的三行（首行汇总 + 状态 + 归类桶）；行数不对即判红
// （「只给分布，不列条目」= 三条非空行，多一行就是又吐条目了）。
func gapLsSummarySlice(t *testing.T, out string) []string {
	t.Helper()
	lines := gapLsCountsNonEmpty(out)
	if len(lines) != 3 {
		t.Fatalf("--summary 要三行（汇总 + 两维分布），得到 %d 行：%q", len(lines), out)
	}
	return lines
}

// TestGapLsSummaryStateCounts1601 —— ① 三格计数与总和（现账 1601 条的形状）。
func TestGapLsSummaryStateCounts1601(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	var recs []map[string]any
	recs = append(recs, gapLsSummaryStateRecs("仍缺", 0, 0)...)       // 现账：未闭 0（正是这条缺口之前的读数）
	recs = append(recs, gapLsSummaryStateRecs("已解", 1533, 1000)...) // 现账：1533 已解
	recs = append(recs, gapLsSummaryStateRecs("不做", 68, 3000)...)   // 现账：68 不做
	if len(recs) != 1601 {
		t.Fatalf("夹具要 1601 条，得到 %d", len(recs))
	}
	gapLsMetaWriteLedger(t, dir, recs)

	rc, out, errb := gapLsMetaRun(t, "gap", "ls", "--summary")
	if rc != 0 {
		t.Fatalf("--summary 账读得到就要 rc=0（仍缺 0 不是失败），得到 %d · stderr=%q", rc, errb)
	}
	lines := gapLsSummarySlice(t, out)
	if want := "账内 1601 条 · 命中 1601 条（只给分布，不列条目）"; lines[0] != want {
		t.Fatalf("首行不对：\n要 %q\n得 %q", want, lines[0])
	}
	// 三格：0 也要印（「无」那种一行什么都不说的输出 = 没给分布）。
	if want := "  按状态：仍缺 0 · 已解 1533 · 不做 68"; lines[1] != want {
		t.Fatalf("状态分布不对：\n要 %q\n得 %q", want, lines[1])
	}
	if !strings.HasPrefix(lines[2], "  按归类桶：") || strings.HasSuffix(lines[2], "：无") {
		t.Fatalf("归类桶分布没给出来：%q", lines[2])
	}

	// 机器面：两维合计都必须 == matched == total（三格之和 = 总数）。
	rc, out, errb = gapLsMetaRun(t, "gap", "ls", "--summary", "--json")
	if rc != 0 {
		t.Fatalf("--summary --json 要 rc=0，得到 %d · stderr=%q", rc, errb)
	}
	var s struct {
		Total   int            `json:"total"`
		Matched int            `json:"matched"`
		ByState map[string]int `json:"by_state"`
		ByKind  map[string]int `json:"by_kind"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &s); err != nil {
		t.Fatalf("--summary --json 不是一行对象：%v · %q", err, out)
	}
	sum := func(m map[string]int) int {
		n := 0
		for _, v := range m {
			n += v
		}
		return n
	}
	if s.Total != 1601 || s.Matched != 1601 {
		t.Fatalf("total/matched 要 1601/1601，得到 %d/%d", s.Total, s.Matched)
	}
	if sum(s.ByState) != 1601 || sum(s.ByKind) != 1601 {
		t.Fatalf("两维合计要各 == 1601：state=%d kind=%d", sum(s.ByState), sum(s.ByKind))
	}
	if s.ByState["仍缺"] != 0 || s.ByState["已解"] != 1533 || s.ByState["不做"] != 68 {
		t.Fatalf("三格逐格不对：%v", s.ByState)
	}
}

// TestGapLsSummaryZeroOpenIsNotFailure —— ② 仍缺 0 ⇒ rc=0（读数档不查条目；含 --count-only 筛空）。
func TestGapLsSummaryZeroOpenIsNotFailure(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	recs := append(gapLsSummaryStateRecs("已解", 2, 0), gapLsSummaryStateRecs("不做", 1, 100)...)
	gapLsMetaWriteLedger(t, dir, recs)

	rc, out, errb := gapLsMetaRun(t, "gap", "ls", "--summary")
	if rc != 0 {
		t.Fatalf("仍缺 0 时 --summary 要 rc=0，得到 %d · stderr=%q", rc, errb)
	}
	if got := gapLsSummarySlice(t, out)[1]; got != "  按状态：仍缺 0 · 已解 2 · 不做 1" {
		t.Fatalf("三格要 0/2/1，得到 %q", got)
	}
	// 同一口径：`--count-only` 筛空也是「数」不是「失败」。
	rc, out, errb = gapLsMetaRun(t, "gap", "ls", "--count-only", "--unit", "没这个件")
	if rc != 0 {
		t.Fatalf("--count-only 筛空要 rc=0，得到 %d · out=%q · stderr=%q", rc, out, errb)
	}
	if !strings.Contains(out, "账内 3 条 · 命中 0 条（只报总数，不列条目）") {
		t.Fatalf("--count-only 筛空仍要给三枚数：%q", out)
	}
}

// TestGapLsSummaryLedgerAbsent8 —— ③ 账读不到 ⇒ rc=8（fail-closed 一条不松 · stdout 0 字节）。
func TestGapLsSummaryLedgerAbsent8(t *testing.T) {
	dir := t.TempDir() // 空状态目录 ⇒ 真源不在盘上
	t.Setenv("ZERG_STATE_DIR", dir)

	rc, out, errb := gapLsMetaRun(t, "gap", "ls", "--summary")
	if rc != exitBlocked {
		t.Fatalf("账缺件要 rc=8，得到 %d · out=%q · stderr=%q", rc, out, errb)
	}
	if strings.TrimSpace(out) != "" {
		t.Fatalf("账读不到时 stdout 要 0 字节，得到 %q", out)
	}
	if !strings.Contains(errb, "真源不在盘上") {
		t.Fatalf("说清「读不到」不是「没有」的判词缺失：%q", errb)
	}
}

// TestGapLsSummaryWithOtherFlags —— ④ 与其他旗标并用不冲突（逐格真跑 · 分布跟收窄面走）。
func TestGapLsSummaryWithOtherFlags(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	var recs []map[string]any
	recs = append(recs, gapLsSummaryStateRecs("已解", 1533, 1000)...)
	recs = append(recs, gapLsSummaryStateRecs("不做", 68, 3000)...)
	gapLsMetaWriteLedger(t, dir, recs)

	plainRC, plainOut, plainErr := gapLsMetaRun(t, "gap", "ls", "--summary")
	if plainRC != 0 {
		t.Fatalf("--summary 要 rc=0，得到 %d · stderr=%q", plainRC, plainErr)
	}
	// `--all` 与缺省 `--summary` 必须**逐字同**（这一档本来就隐式全集，不许两条口径）。
	rc, out, errb := gapLsMetaRun(t, "gap", "ls", "--all", "--summary")
	if rc != 0 || out != plainOut {
		t.Fatalf("`--all --summary` 与 `--summary` 要逐字同：rc=%d/%d\nplain=%q\nall  =%q", plainRC, rc, plainOut, out)
	}
	cases := []struct {
		name string
		argv []string
		want string // 状态分布那一行
	}{
		{"--state", []string{"--summary", "--state", "已解"}, "  按状态：仍缺 0 · 已解 1533 · 不做 0"},
		{"--unit", []string{"--summary", "--unit", "core/cmd/zerg"}, "  按状态：仍缺 0 · 已解 1533 · 不做 68"},
		{"--prio", []string{"--summary", "--prio", "P1"}, "  按状态：仍缺 0 · 已解 1533 · 不做 68"},
		// 桶筛到 0 条也要 rc=0 且三格照出（这条正是旧版吐「无」＋ 退 1 的形态）。
		{"--kind", []string{"--summary", "--kind", "实现"}, "  按状态：仍缺 0 · 已解 0 · 不做 0"},
	}
	for _, c := range cases {
		rc, out, errb = gapLsMetaRun(t, append([]string{"gap", "ls"}, c.argv...)...)
		if rc != 0 {
			t.Fatalf("%s：要 rc=0，得到 %d · stderr=%q", c.name, rc, errb)
		}
		if got := gapLsSummarySlice(t, out)[1]; got != c.want {
			t.Fatalf("%s：状态分布要 %q，得到 %q", c.name, c.want, got)
		}
	}
}

// TestGapLsUnknownByFlagRejected —— 追加格（P93 同族）：`gap ls --by state` 此前**静默吞** —— `--by` 是
// 全族共用的取值旗标（`dev proposal`/`gap add` 在用）⇒ 解析层收下、`gap ls` 没人读 ⇒ 表格档零命中
// rc=1「命中 0 条」：既不分组，也不报「未知旗标」。判据：rc=2 · 逐字点名 + 可用旗标表 · stdout 不许
// 出现「命中」（出现即还是那条假零命中）· 真源缺件也给 2（用法错先于读盘，不是 8）。
func TestGapLsUnknownByFlagRejected(t *testing.T) {
	dir := t.TempDir() // 空状态目录：若先读盘就退 8 ⇒ 本条同时钉住「用法错先于盘面」
	t.Setenv("ZERG_STATE_DIR", dir)

	want := "zerg: 未知旗标 \"--by\"（本命令可用：--summary/--all/--state/--unit/--kind/--prio/--impact/--module/--grep/--limit/--out/--json …）"
	for _, argv := range [][]string{
		{"gap", "ls", "--by", "state"},
		{"gap", "ls", "--by=state"},
	} {
		rc, out, errb := gapLsMetaRun(t, argv...)
		if rc != exitUsage {
			t.Fatalf("%v：要 rc=2（未知旗标），得到 %d · out=%q · stderr=%q", argv, rc, out, errb)
		}
		if !strings.Contains(errb, want) {
			t.Fatalf("%v：首行要点名未知旗标 + 可用旗标表，实得 stderr=%q", argv, errb)
		}
		if strings.Contains(out, "命中") {
			t.Fatalf("%v：拒收档不许吐计数/表格面（「命中 0 条」正是旧病灶），实得 stdout=%q", argv, out)
		}
	}
}
