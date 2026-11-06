// family_gap_ls.go —— `gap ls` 的三枚数（`total` / `matched` / `shown`）与两条**不出条目**的读数档
// （`--count-only` / `--summary`）· 缺口 D24（edge-node 实测）。
//
// 病（现读）：`zerg gap ls --all` 直出 1,387,xxx 字节，而读方（对话/管道）只回前 8000 字符 ⇒
// 用户**拿不到总数**、也**收不窄**：首行之前没有任何计数，`--all` 那一档还绕过一页硬顶
// （`gapLsRowCap`）⇒ 「全量档」既不是可读的一页、也不自报「这不是全集」。
//
// 治（三条都只动读数面 · ✗ 不动真源、✗ 不动退码语义）：
//
//	① **首行无条件给汇总**：`账内 N 条 · 命中 M 条（本次显示前 K 条）` —— 汇总必须在第一行，
//	   任何人面输出（表格 / 计数 / 分布）都先出它；`--all` 也吃一页硬顶 ⇒ 不再吐 1.3MB。
//	② `--count-only`：只回汇总那一行（人面一行业；`--json` ⇒ `{total,matched,shown}`）。
//	③ `--summary`：按状态 / 归类桶给**真分布**（不列条目；`--json` ⇒ 带 `by_state` / `by_kind`）——
//	   ★ 分布算的是**账**（隐式全集；显式 `--state` 才收窄），不是「缺省未闭视图」：未闭 0 条时旧版
//	   把它压成 0 命中 ⇒ 人面「按状态：无」＋ 退码 1（分状态计数等于没有）。现版三格
//	   `仍缺/已解/不做` **零也印**（那三个零值正是最常问的答案），其余状态非零才出。
//	   ★ 退码：读数档**不查条目** ⇒ 账读得到即 0（`仍缺 0` 是成立的答案）；账读不到仍 8。
//
// 口径（与既有面**同源**，不另算一遍）：
//
//	· `total`   = 账内条数（`led.totalN()`）
//	· `matched` = 筛选后真命中数（= 既有 `total` 变量 · 截断前的 `len(out)`）
//	· `shown`   = 本页会真印出的条数（= 既有 `hits` 变量 · `min(matched, 一页硬顶)`)
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// gapLsTally —— 一趟 `gap ls` 的三枚数（唯一口径，见件头）。
type gapLsTally struct {
	Total   int
	Matched int
	Shown   int
}

// gapLsTallyLine —— 人面**首行**（无条件打 · 汇总在第一行）。
//
// 三档只在括号里分家（`--all` 截断那一档要能一眼看出「这不是全集」）：
//
//	表格档 · 未截断：`账内 6 条 · 命中 3 条（本次显示 3 条）`
//	表格档 · 截断  ：`账内 1601 条 · 命中 1601 条（本次显示前 200 条 · 已裁 1401 条，**这不是全集**）`
//	计数档         ：`账内 1601 条 · 命中 1601 条（只报总数，不列条目）`
//	分布档         ：`账内 1601 条 · 命中 1601 条（只给分布，不列条目）`
//
// ★ 缺省未闭档仍保留既有的两句话（`缺省只看未闭` / 全量加「--all」）—— 它们是**范围自报**，
// 与汇总同行不冲突（既有判据按 `strings.Contains` 读这两句 ⇒ 逐字不动）。
func gapLsTallyLine(t gapLsTally, mode string, defaultOpen bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "账内 %d 条 · 命中 %d 条（", t.Total, t.Matched)
	switch mode {
	case gapLsModeCount:
		b.WriteString("只报总数，不列条目")
	case gapLsModeSummary:
		b.WriteString("只给分布，不列条目")
	default:
		if t.Shown < t.Matched {
			fmt.Fprintf(&b, "本次显示前 %d 条 · 已裁 %d 条，**这不是全集**", t.Shown, t.Matched-t.Shown)
		} else {
			fmt.Fprintf(&b, "本次显示 %d 条", t.Shown)
		}
	}
	if defaultOpen {
		b.WriteString(" · 缺省只看未闭；全量加 `--all`")
	}
	b.WriteString("）")
	return b.String()
}

// 三档名字（`mode` 只在本件内流转，✗ 不进旗标面）。
const (
	gapLsModeTable   = "table"
	gapLsModeCount   = "count"
	gapLsModeSummary = "summary"
)

// gapLsDist —— 一张**定序**分布表（键序由调用方给 ⇒ 人面与机器面同序，✗ 不靠 map 遍历序）。
type gapLsDist struct {
	label string
	order []string
	count map[string]int
}

// gapLsDistOf —— 按 `pick` 对 `recs` 逐条计数（闭集外的值不丢：落在表尾的「其余」里）。
func gapLsDistOf(label string, order []string, pick func(gapRecord) string, recs []gapRecord) gapLsDist {
	d := gapLsDist{label: label, order: order, count: map[string]int{}}
	for _, r := range recs {
		d.count[pick(r)]++
	}
	return d
}

// human —— 人面一行：只列**非零**桶（闭集序）· 全零 ⇒ 「无」。
func (d gapLsDist) human() string {
	parts := make([]string, 0, len(d.order))
	for _, k := range d.order {
		if n := d.count[k]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", k, n))
		}
	}
	if len(parts) == 0 {
		return "无"
	}
	return strings.Join(parts, " · ")
}

// gapLsStateMustShow —— 状态分布里**恒出**的三格（0 也印）：这三格就是这张账最常被问的三个答案
// （还欠多少 / 已了结多少 / 决定不做多少）。「按状态：无」那种一行什么都不说 = 分布没给出来。
var gapLsStateMustShow = []string{"仍缺", "已解", "不做"}

// humanState —— 状态分布的人面：闭集序逐格，`gapLsStateMustShow` 三格**零也出**，其余状态只在
// 非零时出（现有的已派/已立项/回归不会因为这一改被藏掉）。
func (d gapLsDist) humanState() string {
	parts := make([]string, 0, len(d.order))
	for _, k := range d.order {
		if n := d.count[k]; n > 0 || gapIn(gapLsStateMustShow, k) {
			parts = append(parts, fmt.Sprintf("%s %d", k, n))
		}
	}
	if len(parts) == 0 {
		return "无"
	}
	return strings.Join(parts, " · ")
}

// jsonObj —— 机器面：**全部闭集键**都出（零也给）⇒ 读方不必猜「缺键 = 0 还是没这一维」。
func (d gapLsDist) jsonObj() map[string]int {
	m := make(map[string]int, len(d.order))
	for _, k := range d.order {
		m[k] = d.count[k]
	}
	return m
}

// gapLsSummaryDists —— 分布两维（状态 / 归类桶），与 `--summary` 人面与机器面**同一份**。
func gapLsSummaryDists(recs []gapRecord) (byState, byKind gapLsDist) {
	byState = gapLsDistOf("state", gapStateClosed, func(r gapRecord) string { return r.State }, recs)
	byKind = gapLsDistOf("kind", gapKindBuckets, gapKindOf, recs)
	return
}

// gapLsEmitCountOnly —— 只回汇总（人面一行业 · `--json` ⇒ `{total,matched,shown}`）。
// ★ `shown` = 若走表格档会印出的条数（`min(matched, 一页硬顶)`）—— 「只报数」不代表「表中无页」，
// 读方要能用同一枚数对齐表格档的首行。
func gapLsEmitCountOnly(inv *invocation, stdout io.Writer, t gapLsTally) {
	if inv.jsonGiven {
		obj := struct {
			Total   int `json:"total"`
			Matched int `json:"matched"`
			Shown   int `json:"shown"`
		}{t.Total, t.Matched, t.Shown}
		if b, err := json.Marshal(obj); err == nil {
			fmt.Fprintln(stdout, string(b))
			return
		}
	}
	fmt.Fprintln(stdout, gapLsTallyLine(t, gapLsModeCount, false))
}

// gapLsEmitSummary —— 按状态 / 归类桶给分布（不列条目 · 机器面同两维）。
func gapLsEmitSummary(inv *invocation, stdout io.Writer, t gapLsTally, recs []gapRecord) {
	byState, byKind := gapLsSummaryDists(recs)
	if inv.jsonGiven {
		obj := struct {
			Total   int            `json:"total"`
			Matched int            `json:"matched"`
			Shown   int            `json:"shown"`
			ByState map[string]int `json:"by_state"`
			ByKind  map[string]int `json:"by_kind"`
		}{t.Total, t.Matched, t.Shown, byState.jsonObj(), byKind.jsonObj()}
		if b, err := json.Marshal(obj); err == nil {
			fmt.Fprintln(stdout, string(b))
			return
		}
	}
	fmt.Fprintln(stdout, gapLsTallyLine(t, gapLsModeSummary, false))
	fmt.Fprintf(stdout, "  按状态：%s\n", byState.humanState())
	fmt.Fprintf(stdout, "  按归类桶：%s\n", byKind.human())
}

// gapLsNarrowHints —— 截断时**可照抄**的收窄命令（D24 ④）：总数 / 分布 / 按桶收窄 / 按页收窄。
// 全用 `progName`（命令面自己的名字）⇒ 拷进终端就能跑，✗ 不写死 `zerg`。
func gapLsNarrowHints(stderr io.Writer) {
	fmt.Fprintf(stderr, "  看总数（一行）：`%s gap ls --all --count-only`\n", progName)
	fmt.Fprintf(stderr, "  看分布（不列条目）：`%s gap ls --all --summary`\n", progName)
	fmt.Fprintf(stderr, "  按归类桶收窄：`%s gap ls --all --kind %s`（四桶：%s）\n",
		progName, gapSolvedKindUnclassified, gapClosedText(gapKindBuckets))
	fmt.Fprintf(stderr, "  按页收窄：`%s gap ls --all --limit 20`（也可 `--state` / `--prio` / `--impact` / `--unit` / `--module` / `--grep`）\n", progName)
}
