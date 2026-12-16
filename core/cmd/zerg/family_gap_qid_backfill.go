package main

// ───────────────────────── 缺口账 qid 结构面（2026-11-05） ─────────────────────────
//
// 病：真源 `zerg-cli-gaps.jsonl` 现读 1,597 行里只有 40 行带 `qid`（版账 `Q-NNN` ↔ 真源
// `GAP-…` 的机器可读对应面**部分**有）。设计稿 `设计-qid启用-20261104.md` §9 已把**可机械
// 对上**的 40 条列成 `map.tsv`（`qid<TAB>gap_id<TAB>来源`）；其余 1,557 条「版账说不上是
// 哪条、真源也说不上是哪条」⇒ **不许编 qid**（§10 明令）。
//
// 本件做两件事（同一支 `gap backfill-qid`）：
//
//	① 可复核回填：`--source <表件>` 驱动 · **外科式**只加 `qid` / `qid_source` 两键
//	   （其余键名与值逐字节不变 · 行序不变 · 末行换行不变）· 已带同号 ⇒ 跳过（幂等）。
//	② 守门：`--check` 档同一发里判「**回填前沿之后**入账的新缺口缺 qid」⇒ rc=1。
//	   存量 1,557 条豁免（前沿之前 ⇒ 不因历史欠账永远红），但新账**一条也绕不过去**
//	   —— 这正是「qid 从部分有推到结构上有」的落点。
//
// 三态纪律（照同族 `gap backfill-unit`）：
//
//	`--check`   只读核对 + 守门（零写 · 发完自校盘上字节未变）· rc：0 干净 / 1 守门命中 / 14 冲突 / 8 读不到
//	`--dry-run` 计划面（只读 · 恒 rc=0）
//	`--yes`     真写（前置：无冲突 · 审计先落盘 · flock 内现读对身份 · 写后读回对拍）
//
// 退码：0 成事/干净 · 1 守门命中 · 2 用法错/表形坏 · 8 读不到/写不进 · 14 冲突拒执。

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// gapQidBackfillFields —— `--json` 可取字段（本面自报读数）。
var gapQidBackfillFields = []string{
	"total", "with_qid", "missing", "mapped", "applied", "idempotent",
	"unmapped_stock", "conflict", "guard_since", "guard_source",
	"new_gap_no_qid", "need_change", "changed_rows", "ledger_sha256",
}

// gapQidSinceFile —— 守门水位件（`<状态目录>/zerg-gap-qid-since` · 一行 `YYYYMMDD`）。
// 给了 `--since` 就压过它；两处都没有 ⇒ 退「回填前沿」= 账内**已带 qid 的行**里最大日期。
// 为什么前沿要取「已带 qid 的行」而不是全账最大日期：新缺口入账会把全账最大日期顶上去，
// 那样水位自己跟着涨 ⇒ 守门永远看不见新账（自欺）。已带 qid 的行是**回填过的**那一批，
// 它们的最大日期才是「存量清到哪一天」的真锚。
const gapQidSinceFile = "zerg-gap-qid-since"

// gapQidMapRow —— 表件一行：`Q-NNN<TAB>GAP-…<TAB>[来源]`。
type gapQidMapRow struct {
	QID    string
	GAPID  string
	Source string
}

// gapQidMapParse —— 表件解析（纯函数 · 无副作用）。空行 / `#` 注释行跳过。
// 列数不是 2–3 / qid 形不合 / gap id 空 ⇒ 逐条记错（**不猜、不截断、不跳过**）。
func gapQidMapParse(raw []byte) ([]gapQidMapRow, []string) {
	var rows []gapQidMapRow
	var errs []string
	body := strings.ReplaceAll(string(raw), "\r\n", "\n")
	for i, ln := range strings.Split(body, "\n") {
		n := i + 1
		s := strings.TrimSpace(ln)
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		cols := strings.Split(s, "\t")
		if len(cols) < 2 || len(cols) > 3 {
			errs = append(errs, fmt.Sprintf("表件第 %d 行：列数 %d（要 2 或 3 列：qid<TAB>gap_id[<TAB>来源]）", n, len(cols)))
			continue
		}
		r := gapQidMapRow{QID: strings.TrimSpace(cols[0]), GAPID: strings.TrimSpace(cols[1])}
		if len(cols) == 3 {
			r.Source = strings.TrimSpace(cols[2])
		}
		if !gglQIDRE.MatchString(r.QID) {
			errs = append(errs, fmt.Sprintf("表件第 %d 行：qid %q 不合 `^Q-[0-9]+$`", n, r.QID))
			continue
		}
		if r.GAPID == "" {
			errs = append(errs, fmt.Sprintf("表件第 %d 行：gap id 空", n))
			continue
		}
		rows = append(rows, r)
	}
	return rows, errs
}

// gapQidDateOK —— 8 位数字日期。
func gapQidDateOK(d string) bool {
	if len(d) != 8 {
		return false
	}
	for i := 0; i < len(d); i++ {
		if d[i] < '0' || d[i] > '9' {
			return false
		}
	}
	return true
}

// gapQidRecDate —— 一条账的日期（`YYYYMMDD`）：先认 `id` 里的 8 位，再退 `found_at` 前 10 位。
// 两处都认不出 ⇒ 空串（不猜成今天 —— 猜出来的水位会把新账静静吞掉）。
func gapQidRecDate(r gapRecord) string {
	if strings.HasPrefix(r.ID, "GAP-") && len(r.ID) >= 12 {
		if d := r.ID[4:12]; gapQidDateOK(d) {
			return d
		}
	}
	if fa := strings.TrimSpace(r.FoundAt); len(fa) >= 10 {
		if d := strings.ReplaceAll(fa[:10], "-", ""); gapQidDateOK(d) {
			return d
		}
	}
	return ""
}

// gapQidOtherKeys —— 一行账**除 `qid` / `qid_source` 外**全部键的规范 JSON（键名排序 · 值原样）。
// 字段面对拍就用它：插入前后这一串必须逐字节相等 ⇒ 「不得改存量行除 qid 外的任何字段」。
func gapQidOtherKeys(raw string) (string, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return "", err
	}
	delete(m, "qid")
	delete(m, "qid_source")
	b, err := json.Marshal(m) // map ⇒ 键名排序 ⇒ 稳定
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// gapQidParityCheck —— 写前自校（逐行）：① 其余键面逐字节不变 ② 读回 qid == 要插的值
// ③ 给了来源 ⇒ 读回 qid_source == 要插的值。任一不成立 ⇒ 拒写（不猜）。
func gapQidParityCheck(oldRaw, newRaw, wantQID, wantSource string) error {
	a, err := gapQidOtherKeys(oldRaw)
	if err != nil {
		return fmt.Errorf("原行解不开（%v）⇒ 拒写", err)
	}
	b, err := gapQidOtherKeys(newRaw)
	if err != nil {
		return fmt.Errorf("插入后解不开（%v）⇒ 拒写", err)
	}
	if a != b {
		return fmt.Errorf("除 qid/qid_source 外的键名与值变了 ⇒ 拒写（字段面对拍不过）")
	}
	var rec gapRecord
	if err := json.Unmarshal([]byte(newRaw), &rec); err != nil {
		return fmt.Errorf("插入后读不回（%v）⇒ 拒写", err)
	}
	if rec.QID != wantQID {
		return fmt.Errorf("`qid` 读回 %q ≠ 要插的 %q ⇒ 拒写", rec.QID, wantQID)
	}
	if wantSource != "" && rec.QIDSource != wantSource {
		return fmt.Errorf("`qid_source` 读回 %q ≠ 要插的 %q ⇒ 拒写", rec.QIDSource, wantSource)
	}
	return nil
}

// gapQidPlanRow —— 待改一行（下标锚 + 要插的键值对）。
type gapQidPlanRow struct {
	Idx    int
	ID     string
	QID    string
	Source string
	Adds   [][2]string
}

// gapQidPlan —— 一次核对的全部读数（纯函数产物 ⇒ `--check` / `--dry-run` / `--yes` 三态同源）。
type gapQidPlan struct {
	Total, WithQID, Missing int
	Applied, Idempotent     int
	UnmappedStock           int // 表件覆盖不了、且本就不带 qid 的存量（豁免 · 不编）
	Rows                    []gapQidPlanRow
	Conflicts               []string // 冲突拒执项（非空 ⇒ 一行都不写）
	NewGapNoQID             []string // 守门命中：水位之后入账、且**回填后仍**缺 qid
}

func gapQidSortedUniq(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

// gapQidPlanBuild —— 纯函数：拿「现读账 + 表件 + 水位」算出三态共用的一份计划。
// 冲突面（任一 ⇒ 整本拒执）：
//   - 账内同一 qid 指两条（存量就已经脏了 —— 先治账，不许在脏账上加号）
//   - 表内同一 qid 指两条（**本单的必测冲突**）
//   - 同一条账被表内两个 qid 指
//   - 表项 gap id 不在账上（表件与真源脱钩 ⇒ 拒执，不静默丢表项）
//   - 账内那条已带**异号** qid
//   - 目标 qid 已被账内另一条占
func gapQidPlanBuild(led gapLedger, mapRows []gapQidMapRow, since string) gapQidPlan {
	var p gapQidPlan
	p.Total = len(led.Recs)
	idx := make(map[string]int, len(led.Recs))
	occ := map[string]string{} // qid → 占它的 gap id
	for i, r := range led.Recs {
		if _, dup := idx[r.ID]; !dup {
			idx[r.ID] = i
		}
		if r.QID != "" {
			p.WithQID++
			if prev, ok := occ[r.QID]; ok && prev != r.ID {
				p.Conflicts = append(p.Conflicts,
					fmt.Sprintf("账内同一 qid %s 已指两条（%s / %s）⇒ 拒执（先治账，不许在脏账上加号）", r.QID, prev, r.ID))
			}
			occ[r.QID] = r.ID
		} else {
			p.Missing++
		}
	}

	byQID := map[string][]string{}
	byGAP := map[string][]string{}
	for _, m := range mapRows {
		byQID[m.QID] = append(byQID[m.QID], m.GAPID)
		byGAP[m.GAPID] = append(byGAP[m.GAPID], m.QID)
	}
	qids := make([]string, 0, len(byQID))
	for q := range byQID {
		qids = append(qids, q)
	}
	sort.Strings(qids)
	for _, q := range qids {
		if ids := gapQidSortedUniq(byQID[q]); len(ids) > 1 {
			p.Conflicts = append(p.Conflicts,
				fmt.Sprintf("同 qid %s 指两条（%s）⇒ 拒执（一号一条）", q, strings.Join(ids, " / ")))
		}
	}
	gaps := make([]string, 0, len(byGAP))
	for g := range byGAP {
		gaps = append(gaps, g)
	}
	sort.Strings(gaps)
	for _, g := range gaps {
		if qs := gapQidSortedUniq(byGAP[g]); len(qs) > 1 {
			p.Conflicts = append(p.Conflicts,
				fmt.Sprintf("同一条 %s 被两个 qid 指（%s）⇒ 拒执", g, strings.Join(qs, " / ")))
		}
	}

	mapped := map[string]bool{}
	for _, m := range mapRows {
		i, ok := idx[m.GAPID]
		if !ok {
			p.Conflicts = append(p.Conflicts, fmt.Sprintf("表件 %s → %s：账内没有这条 id ⇒ 拒执（表与真源脱钩）", m.QID, m.GAPID))
			continue
		}
		rec := led.Recs[i]
		if rec.QID == m.QID {
			p.Idempotent++
			mapped[m.GAPID] = true
			continue
		}
		if rec.QID != "" {
			p.Conflicts = append(p.Conflicts,
				fmt.Sprintf("账内 %s 已带 %s ≠ 表件 %s ⇒ 拒执（不改存量 qid）", m.GAPID, rec.QID, m.QID))
			continue
		}
		if owner, taken := occ[m.QID]; taken && owner != m.GAPID {
			p.Conflicts = append(p.Conflicts,
				fmt.Sprintf("qid %s 已被账内 %s 占 ⇒ 拒执（一号一条）", m.QID, owner))
			continue
		}
		adds := [][2]string{{"qid", m.QID}}
		if m.Source != "" {
			adds = append(adds, [2]string{"qid_source", m.Source})
		}
		mapped[m.GAPID] = true
		p.Rows = append(p.Rows, gapQidPlanRow{Idx: i, ID: m.GAPID, QID: m.QID, Source: m.Source, Adds: adds})
	}
	p.Applied = len(p.Rows)

	// 存量未覆盖 + 守门（守门判的是**回填之后**仍缺 qid 的行：表里点到的单这一发就补齐了）
	for _, r := range led.Recs {
		if r.QID != "" || mapped[r.ID] {
			continue
		}
		p.UnmappedStock++
		if since == "" {
			continue
		}
		if d := gapQidRecDate(r); d != "" && d >= since {
			p.NewGapNoQID = append(p.NewGapNoQID, fmt.Sprintf("%s（%s）", r.ID, d))
		}
	}
	return p
}

// gapQidGuardSince —— 守门水位：`--since` > 水位件 > 「回填前沿」（已带 qid 行的最大日期）。
func gapQidGuardSince(inv *invocation) (string, string, error) {
	if sv := strings.TrimSpace(inv.flagVal("--since")); sv != "" {
		d := strings.ReplaceAll(sv, "-", "")
		if !gapQidDateOK(d) {
			return "", "", fmt.Errorf("`--since` 要 8 位日期（`YYYYMMDD` 或 `YYYY-MM-DD`），得到 %q", sv)
		}
		return d, "--since", nil
	}
	p := filepath.Join(stateDirOf(), gapQidSinceFile)
	if b, err := os.ReadFile(p); err == nil {
		for _, ln := range strings.Split(string(b), "\n") {
			s := strings.TrimSpace(ln)
			if s == "" || strings.HasPrefix(s, "#") {
				continue
			}
			d := strings.ReplaceAll(s, "-", "")
			if !gapQidDateOK(d) {
				return "", "", fmt.Errorf("水位件 %s 首行不是 8 位日期（%q）", p, s)
			}
			return d, "水位件 " + p, nil
		}
	}
	return "", "（无水位 ⇒ 守门未启用）", nil
}

// gapQidFrontier —— 回填前沿：已带 qid 的行里最大的日期。表件一条都没落地 / 账内零 qid ⇒ 空。
func gapQidFrontier(led gapLedger) string {
	frontier := ""
	for _, r := range led.Recs {
		if r.QID == "" {
			continue
		}
		if d := gapQidRecDate(r); d > frontier {
			frontier = d
		}
	}
	return frontier
}

// gapQidPrintList —— 逐条印（上限 20 行 + 余数自报 ⇒ 不静默截断）。
func gapQidPrintList(w io.Writer, title string, items []string) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(w, "  %s: %d 条\n", title, len(items))
	for i, s := range items {
		if i >= 20 {
			fmt.Fprintf(w, "    …（另 %d 条未列）\n", len(items)-20)
			break
		}
		fmt.Fprintf(w, "    · %s\n", s)
	}
}

// gapQidKV —— 三态共用的一份机器面读数（`--json` 投影源）。
func gapQidKV(p gapQidPlan, since, sinceSrc, changed, sha string) map[string]string {
	return map[string]string{
		"total":          strconv.Itoa(p.Total),
		"with_qid":       strconv.Itoa(p.WithQID),
		"missing":        strconv.Itoa(p.Missing),
		"mapped":         strconv.Itoa(len(p.Rows)),
		"applied":        strconv.Itoa(p.Applied),
		"idempotent":     strconv.Itoa(p.Idempotent),
		"unmapped_stock": strconv.Itoa(p.UnmappedStock),
		"conflict":       strconv.Itoa(len(p.Conflicts)),
		"guard_since":    since,
		"guard_source":   sinceSrc,
		"new_gap_no_qid": strconv.Itoa(len(p.NewGapNoQID)),
		"need_change":    strconv.Itoa(p.Applied),
		"changed_rows":   changed,
		"ledger_sha256":  sha,
	}
}

// gapQidBackfillReadout —— 人面读数（三态同一份读法 ⇒ 两态可比）。
func gapQidBackfillReadout(w io.Writer, led gapLedger, p gapQidPlan, since, sinceSrc, sha string) {
	fmt.Fprintf(w, "  真源     : %s（%d 行）\n", led.Path, len(led.Lines))
	fmt.Fprintf(w, "  账内条数 : %d\n", p.Total)
	fmt.Fprintf(w, "  已带 qid : %d（其中表内已落地 %d 条 ⇒ 幂等跳过）\n", p.WithQID, p.Idempotent)
	fmt.Fprintf(w, "  存量缺号 : %d（表件未覆盖 ⇒ **豁免** · 不编号 · 设计稿 §10）\n", p.Missing)
	fmt.Fprintf(w, "  本次可回填: %d 行（只加 qid/qid_source 两键）\n", p.Applied)
	fmt.Fprintf(w, "  回填后仍缺: %d（存量未映射 · 结构性欠账，不是本发失败）\n", p.UnmappedStock)
	fmt.Fprintf(w, "  守门水位 : %s（%s）\n", func() string {
		if since == "" {
			return "未启用"
		}
		return since
	}(), sinceSrc)
	ok := "✓"
	if len(p.NewGapNoQID) > 0 {
		ok = "✗（水位之后入账的新缺口缺 qid ⇒ 守门命中）"
	}
	fmt.Fprintf(w, "  守门命中 : %d 条 %s\n", len(p.NewGapNoQID), ok)
	gapQidPrintList(w, "守门命中清单", p.NewGapNoQID)
	fmt.Fprintf(w, "  冲突     : %d 条\n", len(p.Conflicts))
	gapQidPrintList(w, "冲突清单", p.Conflicts)
	fmt.Fprintf(w, "  真源 sha256: %s\n", sha)
}

// cmdGapBackfillQid —— `zerg gap backfill-qid --source <表件> [--check | --dry-run | --yes]`。
//
// 表件 = 权威对照表（`qid<TAB>gap_id[<TAB>来源]`）：**表是唯一取号口** —— 本命令不从 id /
// 症状 / 任何文本**推** qid（推出来的号是编的号）。存量没进表 ⇒ 保持缺号，只报数。
func cmdGapBackfillQid(inv *invocation, stdout, stderr io.Writer) int {
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	checkMode := inv.hasFlag("--check")
	if checkMode && inv.yes {
		inv.setErr("usage", "check_yes_conflict", "--check 与 --yes 不许同给")
		fmt.Fprintf(stderr, "%s: `--check`（只读核对 · 零写）与 `--yes`（真写）**不许同给** ⇒ 用法错 2\n", progName)
		return exitUsage
	}

	mapPath := strings.TrimSpace(inv.flagVal("--source"))
	if mapPath == "" {
		inv.setErr("usage", "source_required", "缺 --source")
		fmt.Fprintf(stderr, "%s: `gap backfill-qid` 缺 `--source <表件>`（表件一行 `qid<TAB>gap_id[<TAB>来源]`）⇒ 用法错 2（不猜表）\n", progName)
		return exitUsage
	}
	mapRaw, err := os.ReadFile(mapPath)
	if err != nil {
		inv.setErr("blocked", "map_unreadable", err.Error())
		fmt.Fprintf(stderr, "%s: 表件读不到：%v（退码 8 —— 「读不到」不许当绿）\n", progName, err)
		return exitBlocked
	}
	mapRows, merrs := gapQidMapParse(mapRaw)
	if len(merrs) > 0 {
		inv.setErr("usage", "map_shape_bad", merrs[0])
		fmt.Fprintf(stderr, "%s: 表件形坏 ⇒ 拒执（一行都不读账、一行都不写）\n", progName)
		for i, e := range merrs {
			if i >= 20 {
				fmt.Fprintf(stderr, "    …（另 %d 条未列）\n", len(merrs)-20)
				break
			}
			fmt.Fprintf(stderr, "    · %s\n", e)
		}
		return exitUsage
	}
	if len(mapRows) == 0 {
		inv.setErr("usage", "map_empty", "表件零条")
		fmt.Fprintf(stderr, "%s: 表件零条（只有空行/注释）⇒ 用法错 2（不是「回填成功」）\n", progName)
		return exitUsage
	}

	since, sinceSrc, serr := gapQidGuardSince(inv)
	if serr != nil {
		inv.setErr("usage", "since_bad", serr.Error())
		fmt.Fprintf(stderr, "%s: %v ⇒ 用法错 2\n", progName, serr)
		return exitUsage
	}

	led, lerr := readGapLedger()
	if lerr != nil {
		gapLedgerErr(inv, gapReasonPrecondition, lerr.Error(), gapLedgerPath())
		inv.setErr("blocked", "ledger_unreadable", lerr.Error())
		fmt.Fprintf(stderr, "%s: %v（退码 8 —— 「读不到」不许当绿）\n", progName, lerr)
		return exitBlocked
	}
	if !led.Exists {
		gapLedgerErr(inv, gapReasonLedgerAbsent, "真源不在盘上", led.Path)
		inv.setErr("blocked", "ledger_absent", "真源不在盘上")
		fmt.Fprintf(stderr, "%s: 真源不在盘上：%s（退码 8）\n", progName, led.Path)
		return exitBlocked
	}
	if since == "" {
		since = gapQidFrontier(led)
		if since != "" {
			sinceSrc = "回填前沿（已带 qid 行的最大日期）"
		}
	}

	baseSHA := sha256Of(led.Raw)
	p := gapQidPlanBuild(led, mapRows, since)

	// ── ① `--check`：只读核对 + 守门（零写 · 发完自校盘上字节未变）──────────────
	if checkMode {
		inv.changed = boolPtr(false)
		after, aerr := os.ReadFile(led.Path)
		if aerr != nil || sha256Of(after) != baseSHA {
			inv.setErr("blocked", "check_wrote", "只读档盘上字节变了")
			fmt.Fprintf(stderr, "%s: 内部错：`--check` 档盘上字节变了（sha16 before=%s）⇒ 退 8 不给结论\n",
				progName, sha16Of(baseSHA))
			return exitBlocked
		}
		rc := exitOK
		if len(p.Conflicts) > 0 {
			rc = exitConflict
		} else if len(p.NewGapNoQID) > 0 {
			rc = exitFail
		}
		if inv.jsonGiven {
			if jrc := selectJSON(stdout, stderr, inv, inv.path, inv.fields, gapQidKV(p, since, sinceSrc, "0", baseSHA)); jrc != exitOK {
				return jrc
			}
			return rc
		}
		fmt.Fprintf(stdout, "qid 结构面核对（--check · 只读 · 零写 · 前后 sha256 同值）\n")
		gapQidBackfillReadout(stdout, led, p, since, sinceSrc, baseSHA)
		fmt.Fprintf(stderr, "（--check：只读 · 零副作用 —— 未改真源、未写审计）\n")
		return rc
	}

	// ── ② 冲突：任何一档都拒执（`--dry-run` 也把冲突印全 —— 计划面不许「看着像能跑」）──
	if len(p.Conflicts) > 0 {
		inv.changed = boolPtr(false)
		inv.setErr("conflict", "qid_conflict", p.Conflicts[0])
		if inv.jsonGiven {
			if jrc := selectJSON(stdout, stderr, inv, inv.path, inv.fields, gapQidKV(p, since, sinceSrc, "0", baseSHA)); jrc != exitOK {
				return jrc
			}
			return exitConflict
		}
		fmt.Fprintf(stderr, "qid 冲突 ⇒ 拒执（一行都不写 · 真源 sha256=%s 未变）\n", baseSHA)
		gapQidPrintList(stderr, "冲突清单", p.Conflicts)
		return exitConflict
	}

	// ── ③ `--dry-run`：计划面（只读 · 恒 0）────────────────────────────────
	if inv.dryRun {
		inv.changed = boolPtr(false)
		if inv.jsonGiven {
			return selectJSON(stdout, stderr, inv, inv.path, inv.fields, gapQidKV(p, since, sinceSrc, "0", baseSHA))
		}
		fmt.Fprintf(stdout, "将回填 %d 行（`--dry-run` 计划件 · 只加 qid/qid_source · 真源未动、审计未写）\n", p.Applied)
		gapQidBackfillReadout(stdout, led, p, since, sinceSrc, baseSHA)
		fmt.Fprintf(stderr, "（--dry-run：只读 · 零副作用 —— 未改真源、未写审计）\n")
		return exitOK
	}

	// ── ④ 缺 `--yes`：fail-closed 2（一行都不写）──────────────────────────
	if !inv.yes {
		inv.changed = boolPtr(false)
		inv.setErr("usage", "yes_required", "缺 --yes")
		fmt.Fprintf(stderr, "计划件（缺 `--yes`（D2 档）· 零副作用 —— 真源未改、未写审计）\n")
		fmt.Fprintf(stderr, "  真源     : %s（未读——已读；未写）\n", led.Path)
		fmt.Fprintf(stderr, "  要动的面 : 逐条**只加** `qid` / `qid_source` 两键（其余键名与值逐字节不变 · 行序不变）\n")
		fmt.Fprintf(stderr, "  待改     : %d 行\n", p.Applied)
		fmt.Fprintf(stderr, "  ⚠ `--yes` 是**命令行确认档**，不是 `approve` 件（与 `H-10`「不要人签」不冲突）\n")
		return exitUsage
	}

	// ── ⑤ 字段面前置判定（真写之前）──────────────────────────────────────
	if rc := gapFrontJSONFields(inv, stderr, gapQidBackfillFields); rc != exitOK {
		inv.changed = boolPtr(false)
		return rc
	}

	// ── ⑥ 幂等：待改 0 ⇒ 一个字节不写、审计不落 ────────────────────────────
	if p.Applied == 0 {
		inv.changed = boolPtr(false)
		if inv.jsonGiven {
			return selectJSON(stdout, stderr, inv, inv.path, inv.fields, gapQidKV(p, since, sinceSrc, "0", baseSHA))
		}
		fmt.Fprintf(stdout, "新增 0 行改动（表内 %d 条已带同号 ⇒ 跳过 · 幂等命中）· 真源 %d 行逐字节不变（sha256=%s）\n",
			p.Idempotent, len(led.Lines), baseSHA)
		gapQidBackfillReadout(stdout, led, p, since, sinceSrc, baseSHA)
		return exitOK
	}

	// ── ⑦ 真写：flock 内现读对身份 → 外科式插键 → 逐行字段面对拍 → 审计 → 原子替换 ──
	bd, brc, bm := gapLedgerApply(func(fresh gapLedger) ([]string, *gapApplyFail) {
		if sha256Of(fresh.Raw) != baseSHA {
			return nil, &gapApplyFail{Detail: "concurrent_write", RC: exitConflict,
				Msg: fmt.Sprintf("基线 sha16=%s（读入那一刻）· 锁内现读 sha16=%s（写前对身份）",
					sha16Of(baseSHA), sha16Of(sha256Of(fresh.Raw)))}
		}
		fp := gapQidPlanBuild(fresh, mapRows, since)
		if len(fp.Conflicts) > 0 {
			return nil, &gapApplyFail{Detail: "qid_conflict", RC: exitConflict,
				Msg: strings.Join(fp.Conflicts, "；")}
		}
		lines := make([]string, len(fresh.Lines))
		copy(lines, fresh.Lines)
		for _, r := range fp.Rows {
			nl, ierr := gapUnitInjectLine(fresh.Lines[r.Idx], r.Adds)
			if ierr != nil {
				return nil, &gapApplyFail{Detail: "ledger_shape_bad", RC: exitBlocked,
					Msg: fmt.Sprintf("真源第 %d 行（%s）：%v", fresh.No[r.Idx], r.ID, ierr)}
			}
			if perr := gapQidParityCheck(fresh.Lines[r.Idx], nl, r.QID, r.Source); perr != nil {
				return nil, &gapApplyFail{Detail: "ledger_shape_bad", RC: exitBlocked,
					Msg: fmt.Sprintf("真源第 %d 行（%s）：%v", fresh.No[r.Idx], r.ID, perr)}
			}
			lines[r.Idx] = nl
		}
		body := []byte{}
		for _, ln := range lines {
			body = append(body, []byte(ln+"\n")...)
		}
		audit := gapAuditLine{
			At: time.Now().Format(time.RFC3339), Event: gapEventName, GapCmd: "backfill-qid",
			GapID: "（整本账）", GapFP: "（不点名单条）",
			GapStateBefore: "（不改 state）", GapStateAfter: "（不改 state）",
			GapLedgerPath: fresh.Path, GapBeforeSHA: sha256Of(fresh.Raw), GapAfterSHA: sha256Of(body),
			GapBeforeLines: len(fresh.Lines), GapAfterLines: len(lines),
			By: gapByOf(inv), Confirm: "--yes",
		}
		if aerr := appendGapAudit(editAuditPath(), audit); aerr != nil {
			return nil, &gapApplyFail{Detail: "audit_unwritable", RC: exitBlocked, Msg: aerr.Error()}
		}
		return lines, nil
	})
	if brc != exitOK {
		inv.changed = boolPtr(false)
		gapApplyErr(inv, stderr, bd, bm, "backfill-qid")
		return brc
	}
	inv.changed = boolPtr(true)
	if b, rerr := os.ReadFile(led.Path); rerr == nil {
		afterSHA := sha256Of(b)
		if inv.jsonGiven {
			return selectJSON(stdout, stderr, inv, inv.path, inv.fields, gapQidKV(p, since, sinceSrc, strconv.Itoa(p.Applied), afterSHA))
		}
		fmt.Fprintf(stdout, "已回填 qid：新增 %d 行改动（真源 %d 行 · 行序不变 · 除 qid/qid_source 外的键名与值逐字节不变）· 审计已落 1 行\n",
			p.Applied, len(led.Lines))
		gapQidBackfillReadout(stdout, led, p, since, sinceSrc, baseSHA)
		fmt.Fprintf(stdout, "  真源 sha256: %s → %s\n", baseSHA, afterSHA)
		return exitOK
	}
	if inv.jsonGiven {
		return selectJSON(stdout, stderr, inv, inv.path, inv.fields, gapQidKV(p, since, sinceSrc, strconv.Itoa(p.Applied), baseSHA))
	}
	fmt.Fprintf(stdout, "已回填 qid：新增 %d 行改动（真源 %d 行）· 审计已落 1 行\n", p.Applied, len(led.Lines))
	return exitOK
}
