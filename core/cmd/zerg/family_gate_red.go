// family_gate_red.go —— `zerg gate red [--last] [--dir <目录>] [--json <字段>]`（本枚）。
//
// 病：`gate results` 给的是**四数汇读**（通过/失败/不给结论/只报告）；要「这一趟到底红在哪、
// 该去看哪个日志」还得自己在人面里逐行捞、再 copy 日志路径。本命令只做一件事：
// **把最新一趟里状态 ≠ PASS 的行逐条列成「步名 · rc · 耗时 · 日志路径」**。
//
// 复用（✗ 不另写第二套发现器 / 第二套解析器）：
//
//	· 找趟 = `gateResultsFindLast()`（`family_gate_results.go` —— 扫全部趟根取 `results.tsv`
//	  mtime 最新，两个 err 都不吞的既有口径）；
//	· 读表 = `gateResultsReadTSV()`（同一枚，五列逐字照抄：状态 \t 步名 \t rc \t 耗时 \t 日志）；
//	· 状态闭集 = `gateResultsStatuses`（PASS/FAIL/BLOCKED/REPORT）。
//
// 退码（与 `gate results` 同一条纪律：**判的是「读」，不判那一趟的红绿**）：
//
//	0  读通了（**哪怕全是 FAIL** —— 红是那一趟的**历史事实**，逐行落在 stdout 里）
//	1  结果表里有**认不出状态**的行（判不出 ⇒ 不给「全绿」结论）
//	2  用法错（`--last` 与 `--dir` 同给 / 多余位置参数 / `--json` 字段表外）
//	8  **读不到那一趟**（没有现成产物 / `--dir` 指不到 / 结果表读不到 / 空表）⇒ 不给结论
//
// ★ 「无 results.tsv」这一格**绝不**吐「全绿」：走 8 + stderr 明说「不是绿」。
// ★ `--json` **不给字段** ⇒ 出四字段全集（name/rc/secs/log，闭集且恒有值 ⇒ 无歧义）；
//
//	给了字段就是投影（未知字段 ⇒ 2 + stderr 列字段表）。
//
// ★ 只读：`ReadDir` / `Stat` / `ReadFile`，不写不删不改任何日志或结果表。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

// gateRedFields —— `--json` 的字段表（每条非 PASS 行四格，逐字照 `results.tsv` 的列值不翻译）。
var gateRedFields = []string{"name", "rc", "secs", "log"}

func gateRedFieldLegal(f string) bool {
	for _, ok := range gateRedFields {
		if f == ok {
			return true
		}
	}
	return false
}

// gateRedValue —— 一行 × 一字段的取值（逐字照抄，不补零不改写）。
func gateRedValue(r gateResultsRow, f string) string {
	switch f {
	case "name":
		return r.Name
	case "rc":
		return r.RC
	case "secs":
		return r.Secs
	case "log":
		return r.Log
	}
	return ""
}

// gateRedJSON —— 行数组（`--json` 面）：每格一个对象，键按**请求顺序**落（投影也保序）。
// 值用 `json.Marshal` 转义（含制表/引号/非 ASCII），不手搓引号。
func gateRedJSON(reds []gateResultsRow, fields []string) string {
	var b strings.Builder
	b.WriteString("[\n")
	for i, r := range reds {
		if i > 0 {
			b.WriteString(",\n")
		}
		b.WriteString("  {")
		for j, f := range fields {
			if j > 0 {
				b.WriteString(", ")
			}
			v, _ := json.Marshal(gateRedValue(r, f))
			fmt.Fprintf(&b, "%q: %s", f, v)
		}
		b.WriteString("}")
	}
	if len(reds) > 0 {
		b.WriteString("\n")
	}
	b.WriteString("]")
	return b.String()
}

// gateRed —— `gate red [--last] [--dir <目录>] [--json <字段>]`。
func gateRed(inv *invocation, stdout, stderr io.Writer) int {
	dir := strings.TrimSpace(inv.flagVal("--dir"))
	if dir != "" && inv.last {
		inv.setErr("usage", "both_sources", "两个来源不许混")
		fmt.Fprintf(stderr, "%s: `--last`（最近一趟）与 `--dir <目录>`（点名那一趟）是**两个来源** ⇒ 同给 = 用法错 2\n", progName)
		fmt.Fprintf(stderr, "口径：不猜谁优先 —— 猜错就报错那一趟\n")
		return exitUsage
	}
	if len(inv.args) > 0 {
		inv.setErr("usage", "extra_args", "多余位置参数")
		fmt.Fprintf(stderr, "%s: `gate red` 不收位置参数（那一趟由 `--last` / `--dir <目录>` 指）—— 多给了 %q\n", progName, inv.args[0])
		return exitUsage
	}
	fields := inv.fields
	if len(fields) == 0 {
		fields = gateRedFields
	}
	for _, f := range fields {
		if !gateRedFieldLegal(f) {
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
		fmt.Fprintf(stderr, "%s: 读不到 %s（%v）⇒ 不给结论（退码 8）—— **这不是全绿**；那一趟的目录名 `--dir` 是否给对了？\n", progName, tsv, err)
		return exitBlocked
	}
	if len(rows) == 0 {
		inv.setErr("blocked", "results_empty", "结果表没有可判的行")
		fmt.Fprintf(stderr, "%s: %s 里**一行可判的都没有**（认不出的行 %d 条）—— **这不是全绿**（空转/写了半趟）⇒ 不给结论（退码 8）\n",
			progName, tsv, len(bad))
		return exitBlocked
	}

	reds := make([]gateResultsRow, 0, len(rows))
	for _, r := range rows {
		if r.Status != "PASS" {
			reds = append(reds, r)
		}
	}

	if inv.jsonGiven {
		fmt.Fprintln(stdout, gateRedJSON(reds, fields))
	} else {
		fmt.Fprintf(stdout, "那一趟：%s\n", dir)
		fmt.Fprintf(stdout, "结果表：%s —— 步数 %d · 状态≠PASS %d 条\n", tsv, len(rows), len(reds))
		if len(reds) == 0 {
			if len(bad) > 0 {
				fmt.Fprintf(stdout, "红：判不出（有 %d 行认不出状态）—— **不给「全绿」结论**\n", len(bad))
			} else {
				fmt.Fprintf(stdout, "红：0 条 —— 这一趟全绿（%d 步全 PASS）\n", len(rows))
			}
		} else {
			for _, r := range reds {
				fmt.Fprintf(stdout, "  %s · rc=%s · %s · %s\n", r.Name, r.RC, r.Secs, r.Log)
			}
		}
		if len(bad) > 0 {
			fmt.Fprintf(stdout, "⚠ 另有 %d 行认不出状态（%s）⇒ 判不出、不许当绿\n", len(bad), strings.Join(bad, "、"))
		}
	}
	if len(bad) > 0 {
		return exitFail
	}
	return exitOK
}
