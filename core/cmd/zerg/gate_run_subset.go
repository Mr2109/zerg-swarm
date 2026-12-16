// gate_run_subset.go —— `zerg gate run` **子集跑**的「局部」声明（T30 · 2026-11-06）。
//
// 病灶（实测 · P78）：`zerg gate run --step <步名>` 只跑一两步，退码 0、结尾一个 PASS
// ⇒ 输出里**没有任何「局部 / 不代表整档」的字样**（全量 227 步只跑了 1 步），读者把这行 PASS
// 当成「整档绿」是最容易发生、也最贵的误读（整档 = 十几分钟到几十分钟）。
//
// 口径（本件是**唯一**实现处）：
//
//	· 「子集跑」= tail 里出现 `--step` / `--only` / `--last` 任一（逐字列举 · ✗ 通配）；
//	· 子集跑 ⇒ 结尾**必打一行**（`gateRunSubsetNoticeFormat`），并给 `meta.partial=true`；
//	· 整档跑（无筛选）⇒ **不打**这一行、`meta.partial=false`（限定语 ✗ 当常量 ——
//	  整档跑也说「局部」就等于把这条声明贬成噪声，下次没人看）。
//
// 计数真源（✗ 不自己数步骤表 —— `gate.go` 开头那条「只转发、不翻译」）：
//
//	N = 本趟 `results.tsv` 的行数（脚本自己落的账，那才是「跑了哪些步」的真值）；
//	M = 脚本自己的 `--list` 步数（`gateFullStepNames`：与 `gate ls` / 部分趟同一真源）。
//
// 读不回来 ⇒ 该格写 `?`（**✗ 写 0 或猜一个数** —— 假数比没有数更坏）。
package main

import (
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// gateRunSubsetFlags —— 「本次只跑了子集」的筛选旗标（逐字列举 · ✗ 通配）。
//
// `--only-step` 不在此表：它是 `--step` 的**修饰**（只跑那一步、不先跑合成自检），
// 单给 `--only-step` 时脚本仍是整档 —— 真正的筛选意图永远由 `--step` 承担。
var gateRunSubsetFlags = []string{"--step", "--only", "--last"}

// gateRunSubsetFlag —— 本次 tail 里的子集旗标（`""` = 无筛选 = 整档）。
//
// 只认 `--` **之前**的形态：`--` 之后是单步只读透传口（`--root` 一类交给下游命令串的旗标），
// 那一段里的同名旗标不是本命令的筛选意图（与 `gateRootOverride`/`gateRunWantsDryRun` 同规）。
// `--step=<步名>` 与 `--step <步名>` 两种形态都认（`=` 之前取旗标名）。
func gateRunSubsetFlag(tail []string) string {
	for _, a := range tail {
		if a == "--" {
			break
		}
		name := a
		if i := strings.IndexByte(a, '='); i >= 0 {
			name = a[:i]
		}
		for _, k := range gateRunSubsetFlags {
			if name == k {
				return k
			}
		}
	}
	return ""
}

// gateRunSubsetNoticeFormat —— 结尾那一行的**唯一**台词（✗ 别处再抄一份）。
const gateRunSubsetNoticeFormat = "⚠ 本趟只跑了 %s / %s 步（局部）· 不代表整档绿 · 整档请跑 `%s gate run`"

// gateRunRunDir —— 这一趟的产物目录：`--outdir` 显式给的先用它；否则取 `<TMPDIR>` 下
// mtime 落在本次执行窗口内、带 `results.tsv` 的最新一趟（与 `recordRunFreshness` 同一口径，
// ✗ 不另造第二套「哪一趟算这一趟」的判据）。
func gateRunRunDir(outdirArg string, since time.Time) string {
	if outdirArg != "" {
		return outdirArg
	}
	return gateRunNewestOutdirSince(since)
}

// gateRunStepCounts —— （本趟跑了 N 步, 整档 M 步），读不回来那一格给 `"?"`。
// 两格都是**十进制的字符串**（只为把「读不回来」这一态也表达得出来 —— ✗ 用 0 冒充）。
func gateRunStepCounts(root, outdirArg string, since time.Time) (string, string) {
	ran := "?"
	if dir := gateRunRunDir(outdirArg, since); dir != "" {
		if rows, _, err := gateResultsReadTSV(filepath.Join(dir, gateResultsTSV)); err == nil {
			ran = strconv.Itoa(len(rows))
		}
	}
	total := "?"
	if names, err := gateFullStepNames(root); err == nil {
		total = strconv.Itoa(len(names))
	}
	return ran, total
}

// gateRunSubsetNotice —— 子集跑**结尾那一行**。
//
// 只在真跑过（`gateRunSubsetFlag != ""`）时打；打在 **stderr**：stdout 是脚本报告的原样转出
// （`gate.go` 的「只转发、不翻译」），命令面自己的声明不许混进去。返回是否真打过（便于测试/负控）。
func gateRunSubsetNotice(w io.Writer, root, outdirArg string, since time.Time, tail []string) bool {
	if gateRunSubsetFlag(tail) == "" {
		return false // 整档跑：✗ 不许出现这行（限定语不是常量）
	}
	ran, total := gateRunStepCounts(root, outdirArg, since)
	// ★「只跑了 N/M」是**可核的断言**：读数说这一趟其实把整档都跑了（`N ≥ M`）⇒ 不打
	//   （否则「局部」就成了常量台词，真局部那趟反而没人信）；读不回来（`?`）⇒ 也不打
	//   —— 打不出数的声明比不打更坏。
	if ran == "?" {
		return false
	}
	if total != "?" && atoiOr0(ran) >= atoiOr0(total) {
		return false
	}
	fmt.Fprintf(w, gateRunSubsetNoticeFormat+"\n", ran, total, progName)
	return true
}

// atoiOr0 —— 只给上面那条防线用（真值已在 `gateRunStepCounts` 里定过形）。
func atoiOr0(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

// gateRunPartialMeta —— `meta.partial` 的**唯一**置位口（`--json` 面直读）。
//
// 值 = 「本次只跑了子集」的同一个判据（`gateRunSubsetFlag`）⇒ 人面那行与机器面那格**同源**，
// ✗ 不许两处各判一次（一处改了另一处不动 = 声明与人面对不上，正是本缺口要防的那种病）。
func gateRunPartialMeta(inv *invocation, tail []string) bool {
	p := gateRunSubsetFlag(tail) != ""
	inv.metaAddJSON("partial", strconv.FormatBool(p))
	return p
}
