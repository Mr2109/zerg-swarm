// render.go —— 三态渲染（人面 / 行式面 / 机器面）。
//
// 照 §九 M14：**人面是行式面的渲染** —— 两者字段集 / 字段序 / 值文本**逐字节可对应**，
// 差别只在「对齐与表头装饰」；机器面（`--json`）不因 TTY 改形状。
//
//	· TTY（默认）      → 表格式：同名字段表头 + 空格对齐
//	· 非 TTY / --plain → 行式：同名字段表头 + 制表符分隔（不给 TTY 加装饰、不加颜色、不分页）
package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
)

// ttyOf 判 stdout 是不是终端（不引第三方库：字符设备即 TTY）。
// 只判 stdout —— 进度/日志走 stderr，两者分开判（§九 M14：分别判 stdout/stderr）。
func ttyOf(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

// renderRows 出表。tty=false 时走行式（制表符分隔），字段名与字段序与 TTY 一模一样。
//
// ★ TSV 安全（缺口 GAP-20260929-36）：单元格里的换行 / 制表符 / 回车会把行式（TSV）记录**撕裂**成
// 多条物理行 —— task ls 的 description 内嵌换行时，126 条任务输出成 662 物理行，凡按行解析的读面
// （含机器面管道）都把一条拆成多行。照 TSV 规矩把这三类控制符写成转义序列（`\n` / `	` / `\r`）⇒
// 「物理行数 == 条目数」恒成立。转义**只发生在展示层**（人面 / 行式面）；`--json` 面走 selectJSONList、
// JSON 自带转义 ⇒ 不受影响。发生转义时在 stderr 明示（机器面自校：行数 == 条目数）。
func renderRows(stdout, stderr io.Writer, tty bool, cols []string, rows [][]string) {
	renderRowsSect(stdout, stderr, tty, cols, rows, nil)
}

// renderRowsSect —— renderRows ＋ **分段小标题**（D19：`model verify` 的五段各带一行 `── 段名 ──`）。
//
//   - labels 与 rows 等长；该格为空串 ⇒ 该行不要段头；nil ⇒ **逐字节等同旧 renderRows**
//     （转义 / 列宽 / 空集口径走同一份实现，不分家）；
//   - 列宽按**全表**算 ⇒ 段头不吃列、跨段对齐不变；
//   - 段头是**人面装饰**、✗ 不算记录：`--json` 面不走这里（机器面字段一个字节不动）。
//     故本函数下「物理行数 == 条目数」只在无段头（labels 全空）时成立 —— 有段头的读面按
//     `--json` 计条数，✗ 别按物理行数数。
func renderRowsSect(stdout, stderr io.Writer, tty bool, cols []string, rows [][]string, labels []string) {
	// ★ 空集：走 A 形态（stdout 不产生表头 —— 空表的表头会被按行解析的读面当成「一条记录」）。
	//   非空路径一个字节不动。
	if len(rows) == 0 {
		fmt.Fprintln(stderr, emptyResultNotice(""))
		return
	}
	escaped := 0
	escCols := make([]string, len(cols))
	for i, c := range cols {
		escCols[i], _ = tsvEscape(c)
	}
	escRows := make([][]string, len(rows))
	for ri, r := range rows {
		er := make([]string, len(r))
		for ci, v := range r {
			e, n := tsvEscape(v)
			escaped += n
			er[ci] = e
		}
		escRows[ri] = er
	}
	if escaped > 0 {
		fmt.Fprintf(stderr, "共 %d 条（%d 处单元格含换行/制表符 ⇒ 已按 TSV 规矩转义为转义序列，物理行数 == 条目数）\n",
			len(escRows), escaped)
	}
	seg := func(i int) string {
		if labels == nil || i >= len(labels) || labels[i] == "" {
			return ""
		}
		return "── " + labels[i] + " ──"
	}
	if !tty {
		fmt.Fprintln(stdout, strings.Join(escCols, "\t"))
		for i, r := range escRows {
			if h := seg(i); h != "" {
				fmt.Fprintln(stdout, h)
			}
			fmt.Fprintln(stdout, strings.Join(r, "\t"))
		}
		return
	}
	widths := make([]int, len(escCols))
	for i, c := range escCols {
		widths[i] = displayWidth(c)
	}
	for _, r := range escRows {
		for i, v := range r {
			if i < len(widths) && displayWidth(v) > widths[i] {
				widths[i] = displayWidth(v)
			}
		}
	}
	line := func(vals []string) string {
		var parts []string
		for i, v := range vals {
			if i == len(vals)-1 {
				parts = append(parts, v)
				break
			}
			pad := widths[i] - displayWidth(v)
			if pad < 0 {
				pad = 0
			}
			parts = append(parts, v+strings.Repeat(" ", pad))
		}
		return strings.TrimRight(strings.Join(parts, "  "), " ")
	}
	fmt.Fprintln(stdout, line(cols))
	for i, r := range rows {
		if h := seg(i); h != "" {
			fmt.Fprintln(stdout, h)
		}
		fmt.Fprintln(stdout, line(r))
	}
	fmt.Fprintf(stderr, "共 %d 条\n", len(rows))
}

// emptyResultNotice —— **空结果 A 形态的唯一口径**（空集与「查询无命中」共用同一句）：
//
//	空结果：<条件摘要> · 共 0 条（非错）
//
// 为什么要它：`0 条` 此前与「查询没找到」「命令没干活」三者同形（都是空表 + rc=0），
// 读面分不清 ⇒ 要么反复重试、要么把空当错。这里把「**确凿的空**」钉成一句可机读的话：
// 前缀 `空结果：` 点名语义、`共 0 条` 给计数、`（非错）` 明说 rc 不是错。
// 只进 stderr（stdout / `--json` 一个字节都不加 —— 机器面不被提示污染）。
func emptyResultNotice(cond string) string {
	if c := strings.TrimSpace(cond); c != "" {
		return "空结果：" + c + " · 共 0 条（非错）"
	}
	return "空结果：未给筛选条件（全量）· 共 0 条（非错）"
}

// notRunNotice —— **空转**（命令没干活）的唯一口径。它**不是**空结果：rc=8 fail-closed，
// 免得把「没拿到数据源」装成「真的 0 条」（那种假空会让读面以为查过了）。
func notRunNotice(cond, why string) string {
	if c := strings.TrimSpace(cond); c != "" {
		return "空转：" + c + " · 命令没干活（" + why + "）⇒ rc=8 fail-closed，不装成空结果"
	}
	return "空转：命令没干活（" + why + "）⇒ rc=8 fail-closed，不装成空结果"
}

// renderRowsCond 是 renderRows 的三态版：**空集** ⇒ A 形态（stdout 0 字节 · stderr 一行 · rc 由调用方给 0）；
// 非空 ⇒ 逐字节走 renderRows（既有输出格式一字不动）。cond 是条件摘要（`--where …` / `--limit …`）。
func renderRowsCond(stdout, stderr io.Writer, tty bool, cols []string, rows [][]string, cond string) {
	if len(rows) == 0 {
		fmt.Fprintln(stderr, emptyResultNotice(cond))
		return
	}
	renderRows(stdout, stderr, tty, cols, rows)
}

// tsvEscape 把一个单元格收敛成**单物理行**（TSV 安全）：换行 / 制表符 / 回车写成转义序列。
// 返回（转义后文本, 被替换的控制符个数）—— 计数供「行数 == 条目数」机器面自校。
// 无控制符 ⇒ 原样返回、计数 0（绝大多数单元格走这条 ⇒ 零额外分配、零行为差）。
func tsvEscape(s string) (string, int) {
	n := strings.Count(s, "\t") + strings.Count(s, "\n") + strings.Count(s, "\r")
	if n == 0 {
		return s, 0
	}
	return strings.NewReplacer("\t", `\t`, "\n", `\n`, "\r", `\r`).Replace(s), n
}

// displayWidth 按显示宽度算长度（CJK 与全角符号算 2，其余算 1）—— 只为对齐，不改值。
func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		switch {
		case r > unicode.MaxASCII:
			w += 2
		default:
			w++
		}
	}
	return w
}
