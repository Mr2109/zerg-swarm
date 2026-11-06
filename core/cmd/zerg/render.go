// render.go —— 三态渲染（人面 / 行式面 / 机器面）。
//
// 照 §九 M14：**人面是行式面的渲染** —— 两者字段集 / 字段序 / 值文本**逐字节可对应**，
// 差别只在「对齐与表头装饰」；机器面（`--json`）不因 TTY 改形状。
//
//	· TTY（默认）      → 表格式：同名字段表头 + 空格对齐
//	· 非 TTY / --plain → 行式：同名字段表头 + 制表符分隔（不给 TTY 加装饰、不加颜色、不分页）
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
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

// ── `--out <件>` 落盘出口（三族试点：`chat show` / `gap ls` / `task ls`）──────────────────
//
// 先例 = `chat export --out`（`family_chat_export.go`）：落盘 + 回执（路径 / 字节数 / sha256 前 16）。
// 本块把那一套抽成**一处**共用出口（✗ 三族各写一遍），并补上先例缺的两格：
//
//	① **落点判据不另造**：直接走 `fs` 读写面那**一个**解析函数 `fsToolResolveAllowedPath`
//	   （仓根 ＋ 状态目录 ＋ 追加根 · 系统目录闭集与 `..` 穿越照旧拒）⇒ 拒执判词与 `fs` 族同族同句；
//	② **落盘内容 = 命令本来要打给 stdout 的那串字节**（`outEmitRun` 用同一个渲染函数写进缓冲）
//	   ⇒ `zerg … > f` 与 `zerg … --out f` 两份文件的 sha256 **相同**（不必再渲染一遍、也不会两脸漂）。
//
// 口径（三族逐条一致）：
//
//	· 成功后 stdout **只回一行**回执：`已写入 <绝对路径> · <N> 字节 · sha256 <前16>`
//	  —— ✗ 再把全文打到 stdout（那正是本缺口要治的「单次回包 8000 字窗」）；
//	· 路径被拒 / 写不进去 ⇒ **rc=2**（用法错 = 不给结论）且点名原因；✗ 静默退回 stdout 冒充成功；
//	· 不给 `--out` ⇒ 一个字节都不过本块（`outEmitRun` 第一句就是直通旧路径）⇒ 旧行为逐字节不变。
//
// ★ 面⑤ 纪律（`check_flag_registry_parity.go` 的扩散坑）：本块的助手**自己不读 `--out`**
// （助手体内零 `inv.flagVal`）—— 值由**调用命令**读好再当参数传进来 ⇒ 可达闭包不会把 `--out` 摊给整族。

// outEmitReceipt — 回执的**唯一文案**（一处算、三处共用：改口径只改这里）。
func outEmitReceipt(path string, n int, sha16 string) string {
	return fmt.Sprintf("已写入 %s · %d 字节 · sha256 %s", path, n, sha16)
}

// outEmitResolve — `--out` 落点的**唯一解析口**：先判路径（零副作用 · 零请求）⇒ 坏落点不必等命令跑完才报。
// 拒执判词由 `fsToolResolveAllowedPath` 逐条点名（允许根 / 系统目录 / 链接出根）⇒ 本处不另写第二套说法。
func outEmitResolve(inv *invocation, stderr io.Writer, raw string) (string, int) {
	root, rc := fsToolRoot(inv, stderr)
	if rc != exitOK {
		return "", rc
	}
	abs, _, _, _, rc := fsToolResolveAllowedPath(inv, stderr, root, "", "", raw)
	if rc != exitOK {
		return "", rc
	}
	return abs, exitOK
}

// outEmitWrite — 正文**逐字节**落盘 + 一行回执。rc：0 落成 · 2 写不进去（件没落 ⇒ 不许报成功）。
func outEmitWrite(inv *invocation, stdout, stderr io.Writer, abs string, data []byte) int {
	if err := outEmitAtomic(abs, data); err != nil {
		inv.setErr("usage", "out_write_failed", "`--out` 写不进去")
		fmt.Fprintf(stderr, "%s: `--out %s` 写不进去：%v ⇒ 退码 2（件没落 · ✗ 不报成功、✗ 退回 stdout）\n",
			progName, abs, err)
		return exitUsage
	}
	sum := sha256.Sum256(data)
	fmt.Fprintln(stdout, outEmitReceipt(abs, len(data), hex.EncodeToString(sum[:])[:16]))
	return exitOK
}

// outEmitRun — 三族的统一外壳。
//
//	不给 `--out`（`outPath == ""`）⇒ **直通** `run(stdout)`：旧路径一个字节都不经本函数（零行为差）；
//	给了 ⇒ ① 先判落点 ② 把「本来要打给 stdout 的正文」缓冲下来 ③ 成功后落盘、stdout 只回一行回执。
//
// 失败档（`rc != 0`）：缓冲里已有的正文**照旧写到 stdout** —— 借 `--out` 吞掉错误面的既有输出
// 会让「为什么失败」也一起消失（比不落盘更坏）。
func outEmitRun(inv *invocation, stdout, stderr io.Writer, outPath string, run func(io.Writer) int) int {
	if outPath == "" {
		return run(stdout)
	}
	abs, rc := outEmitResolve(inv, stderr, outPath)
	if rc != exitOK {
		return rc
	}
	var buf bytes.Buffer
	if rc := run(&buf); rc != exitOK {
		_, _ = stdout.Write(buf.Bytes())
		return rc
	}
	return outEmitWrite(inv, stdout, stderr, abs, buf.Bytes())
}

// outEmitAtomic — 同目录临时件 + rename（`--out` 半截件不许出现在落点上）。
func outEmitAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".zerg-out-*.tmp")
	if err != nil {
		return err
	}
	name := f.Name()
	if _, err := f.Write(data); err != nil {
		f.Close()
		_ = os.Remove(name)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Chmod(name, 0o644); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}
