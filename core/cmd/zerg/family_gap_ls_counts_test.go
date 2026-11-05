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
	if want := "  按状态：仍缺 201"; lines[1] != want {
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
