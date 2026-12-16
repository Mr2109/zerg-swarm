// family_gate_stats.go —— `zerg gate stats [--last] [--dir <目录>] [--json <字段>]`（D10 · T-06）。
//
// 病：`gate results` 给四数、`gate red` 给红清单，可「这趟慢了没 / 慢在哪三步 / 没跑完的卡在哪」
// 仍得人手把 `results.tsv` 的耗时列排一遍、再翻各步日志末尾捞原因。本命令只做那三件：
//
//	① 首行汇总（一行六格 · 与脚本 `report` 的计数口径同源）：
//	   步骤 46 · 通过 44 · 失败 0 · 只报告 2 · 不给结论 0 · 总耗时 812s
//	② 最慢 3 步（按 `results.tsv` 第 4 列「耗时」降序；平手按表序 —— 不抖）
//	③ 未完成/跳过步与原因（= BLOCKED 行：脚本把「判不了」落成 BLOCKED，超时那只门另在
//	   `results.timeouts.tsv` 侧车点名）；原因取**该步自己**的日志末行，读不到 ⇒ 明说
//	   「未记原因」，✗ 不编
//
// 复用（✗ 不另写第二套发现器 / 第二套解析器）：
//
//	· 找趟 = `gateResultsFindLast()`（`family_gate_results.go`：全部趟根按 `results.tsv` mtime 取最新）
//	· 读表 = `gateResultsReadTSV()`（同一枚：五列逐字照抄 `状态 \t 步名 \t rc \t 耗时 \t 日志`）
//	· 状态闭集 = `gateResultsStatuses`（PASS / FAIL / BLOCKED / REPORT）
//
// 退码（与 `gate results` / `gate red` 同一条纪律：判的是「读」，不判那一趟的红绿）：
//
//	0  读通了（哪怕全是 FAIL —— 红是那一趟的**历史事实**）
//	1  结果表里有**认不出状态 / 缺列**的行（判不出 ⇒ 不许当绿）
//	2  用法错（`--last` 与 `--dir` 同给 / 多余位置参数 / `--json` 字段表外）
//	8  **读不到那一趟**（没有现成产物 / `--dir` 指不到 / 结果表读不到 / 空表）⇒ 不给结论
//
// ★ 「无 results.tsv」这一格**绝不**吐「全绿」：走 8 + stderr 明说「不是绿」。
// ★ 只读：`ReadDir` / `Stat` / `ReadFile`，不写不删不改任何日志、结果表与侧车。
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// gateStatsFields —— `--json` 的字段表（每步五格）。`reason` 只对「未完成/跳过」（BLOCKED）有值：
// 其余档（PASS / FAIL / REPORT）空串 —— 它们没有「没跑完」这回事，✗ 不编一句原因。
var gateStatsFields = []string{"step", "status", "rc", "secs", "reason"}

// gateStatsTopN —— 最慢几步（T-06 逐字：3）。
const gateStatsTopN = 3

// gateStatsReasonMiss —— 原因取不到时的哨兵（日志不在 / 读不到）。✗ 不写「无原因」冒充「没问题」。
const gateStatsReasonMiss = "未记原因（日志不在或读不到）"

// gateStatsReasonEmpty —— 日志在场但**零字节**（empty 档步的正常形态）⇒ 照实说，不编。
const gateStatsReasonEmpty = "日志为空（0 字节）"

func gateStatsFieldLegal(f string) bool {
	for _, ok := range gateStatsFields {
		if f == ok {
			return true
		}
	}
	return false
}

// gateStatsSecs —— 耗时列 ⇒ 秒数。脚本 `run_step` 的落盘式是 `$((t1-t0))s`（整数 + `s`）；
// 认不出 ⇒ (0,false)（进「下界」提示，✗ 不猜成 0 混进总和）。
func gateStatsSecs(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if !strings.HasSuffix(s, "s") {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSuffix(s, "s"))
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// gateStatsReason —— 该行点名的日志件的**末条非空行**（截 160 字符）。只读一个 `os.ReadFile`。
func gateStatsReason(logPath string) string {
	p := strings.TrimSpace(logPath)
	if p == "" {
		return gateStatsReasonMiss
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return gateStatsReasonMiss
	}
	lines := strings.Split(string(b), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		t := strings.TrimSpace(lines[i])
		if t == "" {
			continue
		}
		if r := []rune(t); len(r) > 160 {
			t = string(r[:160]) + "…"
		}
		return t
	}
	return gateStatsReasonEmpty
}

// gateStatsSidecar —— 读两件**附加只读**侧车（脚本 `run_step` 落，可能不在）：
//
//	`<outdir>/results.timeouts.tsv`        `步名 \t 超时标记（人话）`
//	`<outdir>/results.timeouts.cause.tsv`  `步名 \t cause \t 真rc`
//
// 读到哪件算哪件；两件都不在 ⇒ 两个空表（正常档 —— 无超时那趟本就没有这两件）。
func gateStatsSidecar(dir string) (map[string]string, map[string]string) {
	base := strings.TrimSuffix(filepath.Join(dir, gateResultsTSV), ".tsv")
	marks, causes := map[string]string{}, map[string]string{}
	for _, spec := range []struct {
		suffix string
		into   map[string]string
		fmtS   string
	}{
		{".timeouts.tsv", marks, "%s"},
		{".timeouts.cause.tsv", causes, "真rc=%s"},
	} {
		b, err := os.ReadFile(base + spec.suffix)
		if err != nil {
			continue
		}
		for _, ln := range strings.Split(string(b), "\n") {
			parts := strings.Split(ln, "\t")
			if len(parts) < 2 || strings.TrimSpace(parts[0]) == "" {
				continue
			}
			name := strings.TrimSpace(parts[0])
			switch spec.suffix {
			case ".timeouts.tsv":
				spec.into[name] = strings.TrimSpace(parts[1])
			default:
				val := strings.TrimSpace(parts[len(parts)-1])
				via := ""
				if len(parts) >= 3 {
					via = strings.TrimSpace(parts[1])
				}
				if via != "" {
					val = fmt.Sprintf("%s（via=%s）", val, via)
				}
				spec.into[name] = val
			}
		}
	}
	return marks, causes
}

// gateStatsSlowRow —— 最慢清单的一行（名 · 原样耗时 · 秒）。
type gateStatsSlowRow struct {
	Name string
	Secs string
	N    int
}

// gateStatsSlowest —— 按耗时降序取前 N（平手按表序 ⇒ 同输入同输出）。
func gateStatsSlowest(rows []gateResultsRow, n int) []gateStatsSlowRow {
	out := []gateStatsSlowRow{}
	for _, r := range rows {
		sec, ok := gateStatsSecs(r.Secs)
		if !ok {
			continue
		}
		out = append(out, gateStatsSlowRow{Name: r.Name, Secs: r.Secs, N: sec})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].N > out[j].N })
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// gateStats —— `gate stats [--last] [--dir <目录>] [--json <字段>]`。
func gateStats(inv *invocation, stdout, stderr io.Writer) int {
	dir := strings.TrimSpace(inv.flagVal("--dir"))
	if dir != "" && inv.last {
		inv.setErr("usage", "both_sources", "两个来源不许混")
		fmt.Fprintf(stderr, "%s: `--last`（最近一趟）与 `--dir <目录>`（点名那一趟）是**两个来源** ⇒ 同给 = 用法错 2\n", progName)
		return exitUsage
	}
	if len(inv.args) > 0 {
		inv.setErr("usage", "extra_args", "多余位置参数")
		fmt.Fprintf(stderr, "%s: `gate stats` 不收位置参数（那一趟由 `--last` / `--dir <目录>` 指）—— 多给了 %q\n", progName, inv.args[0])
		return exitUsage
	}
	fields := inv.fields
	if len(fields) == 0 {
		fields = gateStatsFields
	}
	for _, f := range fields {
		if !gateStatsFieldLegal(f) {
			inv.setErr("usage", "json_field_unknown:"+f, fmt.Sprintf("未知字段 %q", f))
			return reportBadField(stderr, inv.path, f)
		}
	}

	if dir == "" {
		var ok bool
		var ferr error
		dir, _, ok, ferr = gateResultsFindLast()
		if ferr != nil {
			inv.setErr("blocked", "gate_runs_unreadable", ferr.Error())
			fmt.Fprintf(stderr, "%s: 找「最近一趟」时**读盘读不动** ⇒ 不给结论（退码 8）：%v\n", progName, ferr)
			fmt.Fprintf(stderr, "口径：「看不见」既不是绿、也不等于「没有那一趟」—— 不拿更旧的那一趟充数\n")
			return exitBlocked
		}
		if !ok {
			inv.setErr("blocked", "no_gate_run", "本机没有现成的门禁产物")
			fmt.Fprintf(stderr, "%s: **读不到那一趟**（没有任何 `%s*` 目录带 %s）⇒ 不给结论（退码 8）—— **这不是全绿**\n",
				progName, gateRunPrefix, gateResultsTSV)
			fmt.Fprintf(stderr, "口径：「没回执」不是绿 —— 要么先跑一趟（`zerg gate run`），要么用 `--dir <目录>` 点名\n")
			return exitBlocked
		}
	}
	tsv := filepath.Join(dir, gateResultsTSV)
	rows, bad, err := gateResultsReadTSV(tsv)
	if err != nil {
		inv.setErr("blocked", "results_unreadable", "结果表读不到")
		fmt.Fprintf(stderr, "%s: 读不到 %s（%v）⇒ 不给结论（退码 8）—— **这不是全绿**\n", progName, tsv, err)
		return exitBlocked
	}
	if len(rows) == 0 {
		inv.setErr("blocked", "results_empty", "结果表没有可判的行")
		fmt.Fprintf(stderr, "%s: %s 里**一行可判的都没有**（认不出的行 %d 条）—— 空转/写了半趟 ⇒ 不给结论（退码 8）\n",
			progName, tsv, len(bad))
		return exitBlocked
	}

	counts := map[string]int{}
	total := 0
	unparsable := 0
	for _, r := range rows {
		counts[r.Status]++
		if sec, ok := gateStatsSecs(r.Secs); ok {
			total += sec
		} else {
			unparsable++
		}
	}
	totalText := fmt.Sprintf("%ds", total)
	if unparsable > 0 {
		totalText += fmt.Sprintf("（下界：%d 步耗时认不出）", unparsable)
	}
	slow := gateStatsSlowest(rows, gateStatsTopN)
	marks, causes := gateStatsSidecar(dir)

	// 「未完成/跳过」= BLOCKED（脚本把「判不了」落成这一档；超时那只门另由侧车点名）。
	unfinished := make([]gateResultsRow, 0, counts["BLOCKED"])
	for _, r := range rows {
		if r.Status == "BLOCKED" {
			unfinished = append(unfinished, r)
		}
	}

	if inv.jsonGiven {
		if len(inv.fields) == 0 {
			inv.fields = fields
		}
		inv.metaAddStr("run_dir", dir)
		inv.metaAddStr("results_tsv", tsv)
		inv.metaAddJSON("steps", fmt.Sprintf("%d", len(rows)))
		inv.metaAddJSON("pass", fmt.Sprintf("%d", counts["PASS"]))
		inv.metaAddJSON("fail", fmt.Sprintf("%d", counts["FAIL"]))
		inv.metaAddJSON("blocked", fmt.Sprintf("%d", counts["BLOCKED"]))
		inv.metaAddJSON("report", fmt.Sprintf("%d", counts["REPORT"]))
		inv.metaAddJSON("total_secs", fmt.Sprintf("%d", total))
		inv.metaAddJSON("secs_partial", fmt.Sprintf("%t", unparsable > 0))
		if len(slow) > 0 {
			lines := make([]string, 0, len(slow))
			for _, s := range slow {
				lines = append(lines, s.Name+" · "+s.Secs)
			}
			inv.metaAddStrings("slowest", lines)
		}
		if len(unfinished) > 0 {
			lines := make([]string, 0, len(unfinished))
			for _, r := range unfinished {
				why := gateStatsReason(r.Log)
				if m := marks[r.Name]; m != "" {
					why = m + " · " + why
				}
				if c := causes[r.Name]; c != "" {
					why += " · " + c
				}
				lines = append(lines, r.Name+" · "+why)
			}
			inv.metaAddStrings("unfinished", lines)
		}
		items := make([]map[string]string, 0, len(rows))
		for _, r := range rows {
			reason := ""
			if r.Status == "BLOCKED" {
				reason = gateStatsReason(r.Log)
				if m := marks[r.Name]; m != "" {
					reason = m + " · " + reason
				}
				if c := causes[r.Name]; c != "" {
					reason += " · " + c
				}
			}
			items = append(items, map[string]string{
				"step": r.Name, "status": r.Status, "rc": r.RC, "secs": r.Secs, "reason": reason,
			})
		}
		rc := selectJSONList(stdout, stderr, inv, inv.path, fields, items)
		if rc != exitOK {
			return rc
		}
		if len(bad) > 0 {
			return exitFail
		}
		return exitOK
	}

	// ── 人面：首行汇总（六格）＋ 最慢 3 步 ＋ 未完成/跳过与原因 ──
	fmt.Fprintf(stdout, "步骤 %d · 通过 %d · 失败 %d · 只报告 %d · 不给结论 %d · 总耗时 %s\n",
		len(rows), counts["PASS"], counts["FAIL"], counts["REPORT"], counts["BLOCKED"], totalText)
	fmt.Fprintf(stdout, "那一趟：%s\n", dir)
	fmt.Fprintf(stdout, "结果表：%s（%d 行 · 认不出 %d 行）\n", tsv, len(rows), len(bad))
	if len(slow) == 0 {
		fmt.Fprintf(stdout, "最慢 %d 步：无（耗时列一格都认不出 —— 不猜 0）\n", gateStatsTopN)
	} else {
		fmt.Fprintf(stdout, "最慢 %d 步（按耗时列降序）：\n", gateStatsTopN)
		for i, s := range slow {
			fmt.Fprintf(stdout, "  %d. %s · %s\n", i+1, s.Name, s.Secs)
		}
	}
	if len(unfinished) == 0 {
		fmt.Fprintf(stdout, "未完成/跳过步与原因：0 条（无 BLOCKED —— 这趟没有没跑完的步）\n")
	} else {
		fmt.Fprintf(stdout, "未完成/跳过步与原因：%d 条（BLOCKED = 判不了/未跑完，不计入失败数）\n", len(unfinished))
		for _, r := range unfinished {
			why := gateStatsReason(r.Log)
			if m := marks[r.Name]; m != "" {
				why = m + " · " + why
			}
			if c := causes[r.Name]; c != "" {
				why += " · " + c
			}
			fmt.Fprintf(stdout, "  · %s · rc=%s · %s · 原因：%s\n", r.Name, r.RC, r.Secs, why)
		}
	}
	if counts["REPORT"] > 0 {
		fmt.Fprintf(stdout, "（只报告 %d 条：不计完成、不计不给结论、不影响退码 —— 清单见 `zerg gate red`）\n", counts["REPORT"])
	}
	fmt.Fprintf(stdout, "（本表只记**跑过的**步 ⇒ 部分趟（`--since`）里没跑的步不在表内，本命令不替它猜；总耗时 = 耗时列之和（并行步按墙钟相加，不是墙钟总时长））\n")
	if len(bad) > 0 {
		fmt.Fprintf(stdout, "⚠ 另有 %d 行认不出状态或缺列（%s）⇒ 那几行没进计数，本命令退 1（判不出不许当绿）\n",
			len(bad), strings.Join(bad, "、"))
	}
	if len(bad) > 0 {
		return exitFail
	}
	return exitOK
}
