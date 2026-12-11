// family_gap_views.go —— 缺口账**三视图**（缺口 `GAP-20261026-04` · P1 · 2026-11-05）。
//
// 病（账内逐字）：主账 append-only（`zerg-cli-gaps.jsonl` · 4.3 MB / 1599 行）里 99.7% 是已闭条目，
// 而 `gap ls` 缺省全量吐全部行 ⇒ 人和模型每次都要在噪声里捞「还剩什么没解」；三件事没有只读视图：
//
//	① 积压（只列未闭 · 按优先级/账龄排） ② 趋势（一版一行 · 存量 + 当日流量） ③ 不做（含理由）
//
// 本件只做**派生只读视图**：真源一个字节不动，视图件全部由主账现算（纯函数 —— 同一份账字节 ⇒
// 同一份视图字节，`--check` 才能做逐字节判据）。落点 = `ZERG_STATE_DIR`（与主账同一旋钮）：
//
//	缺口-积压.md    只列仍缺（已派/已立项/回归只报数、不列表 —— 积压 = 还没人接的队列）
//	缺口-趋势.tsv   一版一行（日期 / 存量 / 当日新增与闭账）
//	决定-不做.md    只列 `state=不做`，带 `solved_evidence` 那一格的理由
//
// 纪律（与同族 `export-open` / `gap ls` 同源，不自创第二套）：
//
//	· 脏账（任一行 state/impact/prio 越界）⇒ **不产视图**（rc=1）—— 脏值的结论只许全读给；
//	· 真源读不到 / 不在盘上 ⇒ **8**（「没有」≠「零条」）；借用档 ⇒ **2**（借源旁一个件都不落）；
//	· 写入原子（同目录临时件 → rename）· 幂等（盘上字节已一致 ⇒ 零写盘）；
//	· `--check` = 重算后与盘上件**逐字节**比：全一致 ⇒ 0，缺件/不一致 ⇒ 1；
//	· 人面正文**不截断**（`gap export` 的 200 字符裁断不许带进来 —— 那会把判据/理由截掉）。
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	gapViewBacklogName = "缺口-积压.md"
	gapViewTrendName   = "缺口-趋势.tsv"
	gapViewNoDoName    = "决定-不做.md"

	// gapViewNoReason —— 不做条目没有 `solved_evidence` 时的**逐字**占位（不是猜、不是空白）。
	gapViewNoReason = "（账上未写理由）"
)

// gapViewArtifact —— 一件视图：名字 / 落点 / 行数 / 整件字节 / sha256（`--check` 的预期值）。
type gapViewArtifact struct {
	Name string
	Path string
	Rows int
	Body []byte
	SHA  string
}

// gapViewFields —— `gap view --json` 的字段表（一件视图一条记录）。
var gapViewFields = []string{"view", "path", "rows", "bytes", "sha256", "status"}

// 排序秩**不在这里另造一把尺**：直接复用 `gapPrioRank`（`family_gap_export.go` · P0<P1<P2 ·
// 未知排最后 · 未知档是具名常量 `gapPrioRankUnknown`）。本件原有一枚同形的 `gapViewPrioRank`
// 已撤：它把「未知排最后」写成**裸数字** `9` ⇒ 命令面契约门 T3 把它读成「不在退码真源表里的
// 退出码」（`return 9` 与 `return <rc>` 同形）。排序秩不是退码，故按 §「不另造第二把尺」并进
// 既有那一枚 —— 闭集外的 prio 在更早一处就已判红（`gapViewLedger` 的脏账自查）。

// gapViewDay —— RFC3339 / RFC3339Nano → `YYYY-MM-DD`；解不开 ⇒ ""（不猜日期）。
func gapViewDay(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02")
		}
	}
	return ""
}

// gapViewDayOf —— 字符串日期 → time.Time（只认 `YYYY-MM-DD`）。
func gapViewDayOf(day string) (time.Time, bool) {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// gapViewCloseDay —— 一条已闭条目的**闭账日**：`solved_at` 优先；老行没有这一格 ⇒ 退到 `found_at`
// （账上没有别的时刻可用 —— 宁可把老账的闭账记在入账日，也不把它算到「今天」上）。
func gapViewCloseDay(r gapRecord) string {
	if d := gapViewDay(r.SolvedAt); d != "" {
		return d
	}
	return gapViewDay(r.FoundAt)
}

// gapViewMDCell —— Markdown 表格单元：竖线转义、换行压成 `⏎`（表格里不许断行）。
func gapViewMDCell(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\n", " ⏎ ")
	s = strings.ReplaceAll(s, "|", `\|`)
	return strings.TrimSpace(s)
}

// gapViewTSVCell —— TSV 单元：制表/换行压成空格（列数不许被正文带歪）。
func gapViewTSVCell(s string) string {
	s = strings.ReplaceAll(s, "\t", " ")
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return strings.TrimSpace(s)
}

// gapViewSourceLine —— 三件视图共用的真源锚（文件名 + 整件 sha256 + 行数）——**不写绝对路径**
// （同一份账在不同机器/临时目录下产出的字节必须一致，`--check` 才有意义）。
func gapViewSourceLine(led gapLedger, prefix string) string {
	sum := sha256.Sum256(led.Raw)
	return fmt.Sprintf("%s`%s`（sha256 %s · %d 行）", prefix, gapLedgerFile, hex.EncodeToString(sum[:]), len(led.Lines))
}

// gapViewBacklogBuild —— `缺口-积压.md`：**只列仍缺**（原文逐字：「只列仍缺」）。
//
// 为什么把已派/已立项/回归挡在表外：积压 = **还没人接、还没排期的待办队列**；这三态已经有人/已排期，
// 再列进来会把「下一步该捡什么」重新搅浑（那正是本缺口要治的病）。它们的条数写在头行里，不丢。
// 排序 = 优先级 → 悬了天数（降序）→ id。
func gapViewBacklogBuild(led gapLedger) ([]byte, int) {
	open := make([]gapRecord, 0, len(led.Recs))
	byState := map[string]int{}
	for _, r := range led.Recs {
		if !gapIn(gapOpenStates, r.State) {
			continue
		}
		byState[r.State]++
		if r.State == gapStOpen {
			open = append(open, r)
		}
	}
	// 账龄基准日 = 账内**最新** `found_at`（不用「今天」：视图必须是账字节的纯函数，否则 `--check`
	// 每天都会红一次 —— 那会把「账变了」与「日历翻页了」混成同一个信号）。
	anchor := ""
	for _, r := range led.Recs {
		if d := gapViewDay(r.FoundAt); d > anchor {
			anchor = d
		}
	}
	dayGap := func(r gapRecord) int {
		fd := gapViewDay(r.FoundAt)
		a, aok := gapViewDayOf(anchor)
		f, fok := gapViewDayOf(fd)
		if !aok || !fok {
			return -1
		}
		return int(a.Sub(f).Hours() / 24)
	}
	sort.SliceStable(open, func(i, j int) bool {
		pi, pj := gapPrioRank(open[i].Prio), gapPrioRank(open[j].Prio)
		if pi != pj {
			return pi < pj
		}
		di, dj := dayGap(open[i]), dayGap(open[j])
		if di != dj {
			return di > dj
		}
		return open[i].ID < open[j].ID
	})
	var b strings.Builder
	openTotal := byState["仍缺"] + byState["已派"] + byState["已立项"] + byState["回归"]
	fmt.Fprintf(&b, "# 缺口积压（仍缺 %d 条 · 未闭合计 %d 条）\n\n", len(open), openTotal)
	fmt.Fprintf(&b, "- 真源：%s\n", gapViewSourceLine(led, ""))
	fmt.Fprintf(&b, "- 未闭：%d 条（仍缺 %d · 已派 %d · 已立项 %d · 回归 %d）\n",
		openTotal, byState["仍缺"], byState["已派"], byState["已立项"], byState["回归"])
	fmt.Fprintf(&b, "- 本件只列**仍缺** %d 条；已派/已立项/回归（%d 条）不进积压（已有人/已排期）—— 全未闭看 `zerg gap ls`\n",
		len(open), openTotal-len(open))
	if anchor != "" {
		fmt.Fprintf(&b, "- 账龄基准日：%s（账内最新 `found_at`；「悬了几天」= 基准日 − 创建日）\n", anchor)
	}
	b.WriteString("- 排序：优先级 → 悬了几天（降序）→ id\n\n")
	b.WriteString("| id | 优先级 | 状态 | 创建日 | 悬了几天 | 症状 | 想要 |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- | --- |\n")
	for _, r := range open {
		days := "-"
		if d := dayGap(r); d >= 0 {
			days = strconv.Itoa(d)
		}
		created := gapViewDay(r.FoundAt)
		if created == "" {
			created = "-"
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %s |\n",
			gapViewMDCell(r.ID), gapViewMDCell(r.Prio), gapViewMDCell(r.State), created, days,
			gapViewMDCell(r.Symptom), gapViewMDCell(gapWantText(r)))
	}
	return []byte(b.String()), len(open)
}

// gapViewNoDoBuild —— `决定-不做.md`：只列 `state=不做`；排序 = 闭账日（降序）→ id。
func gapViewNoDoBuild(led gapLedger) ([]byte, int) {
	noDo := make([]gapRecord, 0, len(led.Recs))
	for _, r := range led.Recs {
		if r.State == gapStWontDo {
			noDo = append(noDo, r)
		}
	}
	sort.SliceStable(noDo, func(i, j int) bool {
		di, dj := gapViewCloseDay(noDo[i]), gapViewCloseDay(noDo[j])
		if di != dj {
			return di > dj
		}
		return noDo[i].ID < noDo[j].ID
	})
	withReason := 0
	for _, r := range noDo {
		if strings.TrimSpace(r.Evidence) != "" {
			withReason++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# 决定不做（%d 条）\n\n", len(noDo))
	fmt.Fprintf(&b, "- 真源：%s\n", gapViewSourceLine(led, ""))
	fmt.Fprintf(&b, "- 不做：%d 条（有理由 %d · 缺理由 %d）\n", len(noDo), withReason, len(noDo)-withReason)
	b.WriteString("- 排序：决定日（降序）→ id\n")
	b.WriteString("- 理由 = 真源 `solved_evidence` 那一格（老行没有 ⇒ 逐字占位「" + gapViewNoReason + "」，不猜）\n\n")
	b.WriteString("| id | 优先级 | 影响面 | 决定日 | 症状 | 理由 |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- |\n")
	for _, r := range noDo {
		reason := strings.TrimSpace(r.Evidence)
		if reason == "" {
			reason = gapViewNoReason
		}
		day := gapViewCloseDay(r)
		if day == "" {
			day = "-"
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s |\n",
			gapViewMDCell(r.ID), gapViewMDCell(r.Prio), gapViewMDCell(r.Impact), day,
			gapViewMDCell(r.Symptom), gapViewMDCell(reason))
	}
	return []byte(b.String()), len(noDo)
}

// gapViewTrendBuild —— `缺口-趋势.tsv`：**一版一行**（每个账内活动日一行）。
//
// 存量回推口径（账上没有状态历史，只能这样回推 —— 表头逐字写出，不冒充精确历史）：
//
//	总数(D) = `found_at ≤ D` 的条（解不开 `found_at` 的老行算「一直都在」）
//	已解(D) = `state=已解` 且闭账日 ≤ D     不做(D) = `state=不做` 且闭账日 ≤ D
//	未闭(D) = 总数 − 已解 − 不做            未闭四态按**现态**分列（历史行 = 今天的现态）
//	新增(D) = `found_at = D` 的条            当日闭账(D) = 闭账日 = D 的条（已解 + 不做）
//
// 日期集合 = 账内出现过的 `found_at` 日 ∪ 闭账日（不引入「今天」⇒ 同一份账 ⇒ 同一份字节）。
func gapViewTrendBuild(led gapLedger) ([]byte, int) {
	dates := map[string]bool{}
	found := make([]string, len(led.Recs))
	closed := make([]string, len(led.Recs))
	for i, r := range led.Recs {
		found[i] = gapViewDay(r.FoundAt)
		if found[i] != "" {
			dates[found[i]] = true
		}
		if r.State == gapStSolved || r.State == gapStWontDo {
			closed[i] = gapViewCloseDay(r)
			if closed[i] != "" {
				dates[closed[i]] = true
			}
		}
	}
	days := make([]string, 0, len(dates))
	for d := range dates {
		days = append(days, d)
	}
	sort.Strings(days)

	var b strings.Builder
	b.WriteString("# 缺口趋势 · 一版一行（每行 = 截至该日的存量 + 当日流量）\n")
	fmt.Fprintf(&b, "# 真源：%s\n", gapViewSourceLine(led, ""))
	b.WriteString("# 口径：存量按 `found_at` / `solved_at` 回推（缺 `solved_at` 的已闭条按 `found_at` 计入）；\n")
	b.WriteString("#       `未闭` = 总数 − 已解 − 不做（含「当时未闭、现已闭」的条）；\n")
	b.WriteString("#       四态分列只计**现仍未闭**的条（账上没有状态历史）⇒ 四列之和 ≤ 未闭，差额 = 当时未闭、现已闭；\n")
	b.WriteString("#       时间列一律取账内出现过的日期（不引入「今天」⇒ 同一份账 ⇒ 同一份字节）\n")
	b.WriteString("日期\t总数\t已解\t不做\t未闭\t仍缺\t已派\t已立项\t回归\t新增\t当日闭账\n")
	for _, d := range days {
		total, solved, noDo, added, closedToday := 0, 0, 0, 0, 0
		openStates := map[string]int{}
		for i := range led.Recs {
			f := found[i]
			// 总数：解不开 found_at ⇒ 算「一直都在」（不因缺一格把老行漏掉）
			if f == "" || f <= d {
				total++
			}
			if f == d {
				added++
			}
			switch led.Recs[i].State {
			case gapStSolved:
				if (f == "" || f <= d) && (closed[i] == "" || closed[i] <= d) {
					solved++
				}
			case gapStWontDo:
				if (f == "" || f <= d) && (closed[i] == "" || closed[i] <= d) {
					noDo++
				}
			default:
				if gapIn(gapOpenStates, led.Recs[i].State) && (f == "" || f <= d) {
					openStates[led.Recs[i].State]++
				}
			}
			if closed[i] != "" && closed[i] == d {
				closedToday++
			}
		}
		openTotal := total - solved - noDo
		fmt.Fprintf(&b, "%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\n",
			d, total, solved, noDo, openTotal,
			openStates["仍缺"], openStates["已派"], openStates["已立项"], openStates["回归"],
			added, closedToday)
	}
	return []byte(b.String()), len(days)
}

// gapViewArtifacts —— 三件视图的唯一生成口（顺序 = 积压 / 趋势 / 不做，人面与 `--json` 同序）。
func gapViewArtifacts(led gapLedger) ([]gapViewArtifact, error) {
	// 脏账不产视图（与本族 `gap ls` / `gap export-open` 同一条自查、同一套闭集）。
	// 视图件是给人和模型直接读的 ⇒ 更不许把越界值「原样抄进去」当成结论。
	for i, r := range led.Recs {
		if field, val, bad := gapOutOfRangeOne(r); bad {
			return nil, fmt.Errorf("账内越界：第 %d 行 %s 越界（值 %q）⇒ 不产视图（清账后重跑）", led.No[i], field, val)
		}
	}
	type build struct {
		name string
		fn   func(gapLedger) ([]byte, int)
	}
	builds := []build{
		{gapViewBacklogName, gapViewBacklogBuild},
		{gapViewTrendName, gapViewTrendBuild},
		{gapViewNoDoName, gapViewNoDoBuild},
	}
	out := make([]gapViewArtifact, 0, len(builds))
	for _, bd := range builds {
		body, rows := bd.fn(led)
		sum := sha256.Sum256(body)
		out = append(out, gapViewArtifact{
			Name: bd.name,
			Path: filepath.Join(stateDirOf(), bd.name),
			Rows: rows,
			Body: body,
			SHA:  hex.EncodeToString(sum[:]),
		})
	}
	return out, nil
}

// gapViewsWriteAtomic —— 同目录临时件 → rename（半截件永远不出现在目标名上）。
// 与 `gapViewWriteAtomic`（未闭投影那一件）同形；分开一件是因为临时件前缀不同（排查时一眼分得清）。
func gapViewsWriteAtomic(path string, content []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".zerg-gap-view-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	fail := func(e error) error {
		_ = f.Close()
		_ = os.Remove(tmp)
		return e
	}
	if _, err := f.Write(content); err != nil {
		return fail(err)
	}
	if err := f.Sync(); err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// cmdGapView —— `zerg gap view [--check] [--json <字段>]`：缺口账三视图。
//
//	缺省     重算三件并落盘（幂等：盘上字节已一致 ⇒ 零写盘）
//	--check  只读：重算后与盘上件**逐字节**比（全一致 0 · 缺件/不一致 1）
//
// 退码：0 落盘/幂等命中/校验全一致 · 1 脏账（不产）或校验不一致/写不进 · 2 借用档拒执 ·
// 8 真源读不到（「读不到」不许当「没有」）。
func cmdGapView(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		inv.setErr("usage", "json_fields_required", "--json 不给字段")
		fmt.Fprintf(stderr, "%s: `--json` 要给逗号分隔的字段（本族口径 = 用法错 2）\n", progName)
		fmt.Fprintf(stderr, "可选字段: %s\n", strings.Join(gapViewFields, ","))
		return exitUsage
	}
	// 借用档 = 只读借别人的真源 ⇒ 借源旁一个件都不落（本命令天然要写状态目录 ⇒ 硬拒）。
	if rc := gapBorrowUsageRefusal(inv, stderr); rc != exitOK {
		return rc
	}
	if _, armed, _ := gapBorrowResolve(); armed {
		inv.setErr("usage", "borrow_read_only", "只读借用档 ⇒ 不产视图")
		fmt.Fprintf(stderr, "%s: 只读借用档（`%s`）⇒ 不产视图：借源旁一个件都不造；要产请撤掉旋钮\n", progName, gapBorrowEnv)
		return exitUsage
	}
	led, err := readGapLedger()
	if err != nil {
		gapLedgerErr(inv, gapReasonPrecondition, err.Error(), gapLedgerPath())
		gapLedgerErrFirstLine(stderr, gapReasonPrecondition)
		fmt.Fprintf(stderr, "%s: %v\n", progName, err)
		fmt.Fprintf(stderr, "真源 = %s；「读不到」不许当「没有」（退码 8）\n", gapLedgerPath())
		gapLedgerUnreadableHint(stderr, gapLedgerPath())
		return exitBlocked
	}
	if !led.Exists {
		gapLedgerErr(inv, gapReasonLedgerAbsent, "真源不在盘上", led.Path)
		gapLedgerErrFirstLine(stderr, gapReasonLedgerAbsent)
		fmt.Fprintf(stderr, "%s: 真源不在盘上：%s（退码 8 —— 「读不到」不许当绿）\n", progName, led.Path)
		gapLedgerAbsentHint(stderr, led.Path)
		return exitBlocked
	}
	arts, berr := gapViewArtifacts(led)
	if berr != nil {
		inv.setErr("failed", "ledger_out_of_range", berr.Error())
		fmt.Fprintf(stderr, "%s: %v\n", progName, berr)
		fmt.Fprintf(stderr, "  ⇒ 判红 1（脏账不产视图 —— 脏值的结论只许全读给；修法同 `gap ls`）\n")
		return exitFail
	}

	check := inv.hasFlag("--check")
	// ★ 2026-12-10（Mr2109 拍 A · 门131 破承诺 A）：`gap view` 是**看**的命令，默认**零写盘**。
	//   原来裸跑就重写三份报表件（实测 mtime 每次跳）⇒ 门131 判「零授权写盘」。
	//   口径：默认只打屏＋报「将写」；要真落件得显式给 `--out <目录>`
	//   （复用**已注册**的 `--out`，不动解析器/旗标注册表 ⇒ 不碰门73 的对拍面）。
	outDir := strings.TrimSpace(inv.flagVal("--out"))
	writeOK := outDir != ""
	// ★ 机器面（`--json`）：stdout **只许**是那一个 JSON 包封 —— 人面逐行一律不印
	//   （与本族 `gap ls --json` 同一条：包封前多一行「账内 N 条」就会把解析打成碎片）。
	human := !inv.jsonGiven
	say := func(format string, args ...any) {
		if human {
			fmt.Fprintf(stdout, format, args...)
		}
	}
	rows := make([]map[string]string, 0, len(arts))
	matched, written := 0, 0
	rc := exitOK
	if check {
		say("缺口三视图 · 校验（重算 vs 盘上件 · 逐字节）\n")
	} else {
		say("缺口三视图 · 生成（真源一字不动）\n")
	}
	for _, a := range arts {
		old, rerr := os.ReadFile(a.Path)
		exists := rerr == nil
		same := exists && bytes.Equal(old, a.Body)
		status := ""
		switch {
		case check && same:
			status = "match"
			matched++
			say("  一致   %s  %d 行 / %d B · sha256 %s\n", a.Name, a.Rows, len(a.Body), a.SHA)
		case check && !exists:
			status = "missing"
			rc = exitFail
			say("  缺件   %s  应 %d 行 / %d B · sha256 %s（盘上没有）\n", a.Name, a.Rows, len(a.Body), a.SHA)
		case check:
			status = "differ"
			rc = exitFail
			diskSum := sha256.Sum256(old)
			onDisk := hex.EncodeToString(diskSum[:])
			say("  不一致 %s  应 %d 行 / %d B · sha256 %s；盘上 %d B · sha256 %s\n",
				a.Name, a.Rows, len(a.Body), a.SHA, len(old), onDisk)
		case same:
			status = "unchanged"
			say("  未重写 %s（幂等命中：盘上字节已一致）%d 行 / %d B · sha256 %s\n",
				a.Name, a.Rows, len(a.Body), a.SHA)
		case !writeOK:
			// 默认档：只报计划，一个字节都不落（这就是门131 要的「只读旗标真生效」）。
			status = "planned"
			say("  待写   %s  %d 行 / %d B · sha256 %s（默认不落盘；加 --out <目录> 才写）\n",
				a.Name, a.Rows, len(a.Body), a.SHA)
		default:
			dst := a.Path
			if outDir != "" {
				dst = filepath.Join(outDir, a.Name)
			}
			if werr := gapViewsWriteAtomic(dst, a.Body); werr != nil {
				inv.setErr("failed", "write_failed", werr.Error())
				fmt.Fprintf(stderr, "%s: 视图写不进 %s：%v（退码 1 —— 派生件不落，真源不受影响）\n",
					progName, dst, werr)
				return exitFail
			}
			status = "written"
			written++
			say("  已写   %s  %d 行 / %d B → %s\n", a.Name, a.Rows, len(a.Body), a.Path)
		}
		rows = append(rows, map[string]string{
			"view":   a.Name,
			"path":   a.Path,
			"rows":   strconv.Itoa(a.Rows),
			"bytes":  strconv.Itoa(len(a.Body)),
			"sha256": a.SHA,
			"status": status,
		})
	}
	sum := sha256.Sum256(led.Raw)
	srcSHA := hex.EncodeToString(sum[:])
	if check {
		if rc == exitOK {
			say("  ⇒ %d/%d 一致：与账（sha256 %s · %d 行）逐字节相同\n",
				matched, len(arts), srcSHA, len(led.Lines))
		} else {
			say("  ⇒ %d/%d 一致 ⇒ 判红 1（重算：`%s gap view`）\n", matched, len(arts), progName)
			fmt.Fprintf(stderr, "%s: 视图件与账不一致/缺件 ⇒ 1（`%s gap view` 重算后再判）\n", progName, progName)
		}
	} else {
		say("  真源：%s · %d 行 · sha256 %s\n", gapLedgerFile, len(led.Lines), srcSHA)
		say("  ⇒ 复核：`%s gap view --check`（逐字节比；不一致 ⇒ 1）\n", progName)
	}
	if inv.jsonGiven {
		if jrc := selectJSONList(stdout, stderr, inv, inv.path, inv.fields, rows); jrc != exitOK {
			return jrc
		}
		// ★ 机器面也要把**校验结论**带出来（`--check` 不一致 ⇒ 1）：包封发得出去 ≠ 判绿。
		return rc
	}
	return rc
}
