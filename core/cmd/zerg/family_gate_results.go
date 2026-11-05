// family_gate_results.go —— `zerg gate results --last [--json]`（缺口 `Q-111` / `B-8` · 2026-09-23）。
//
// 病灶（`缺口-命令面-20260923.md` 那一族逐字）：**没有** `zerg gate results --last [--json]` ——
// 今天查「上趟门禁四数（通过/失败/不给结论/只报告）」只能人手去 `/tmp/…` 翻 `results.tsv` 与
// `.out` 尾巴。本命令把那次翻找**变成一条命令**。
//
// 读的是**现成的**产物（一次门禁跑完留在盘上的三件）：
//
//	那一趟目录 = `<TMPDIR>/zerg-gates-<YYYYmmdd-HHMMSS>`（脚本自己的默认命名；
//	               `--candidate` 档落在 `dist/candidates/<id>/gate` ⇒ 用 `--dir` 点名）
//	  ├── results.tsv   结果表：`状态 \t 步名 \t rc \t 耗时 \t 日志路径`（脚本 `run_step` 逐行落）
//	  └── NN-<步名>.log 每步**自己的**日志（脚本硬规矩①：一步一个文件，谁不覆盖谁）
//
// 四数（人面）与 `items`（机器面）**同源**：都从 `results.tsv` 数出来，口径与脚本自己的
// `count_pass/count_fail/count_blocked/count_report` 与 `_exit_rc` **逐字对齐**（脚本是唯一真源；
// 这里不另立一套判定 —— 四个状态字样就是脚本 `_judge` 的四档出口）。
//
// ★ 本命令的退码判的是**读**，不判那一趟的**红绿**：
//
//		0  读通了（**哪怕那一趟里全是 FAIL** —— 那一趟的总退码在数据里：人面那一行 / `meta.exit_code`）
//		1  结果表里有**认不出状态**的行（判不出 ⇒ 不许当绿）
//		2  用法错（`--last` 与 `--dir` 同给 / 多余位置参数 / `--json` 字段表外）
//		8  **读不到那一趟**（没有现成产物 / `--dir` 指不到 / 结果表读不到 / 空表）⇒ 不给结论
//
//	  —— 为什么不让本命令的退码 = 那一趟的总退码：那一趟早已结束，它的红绿是**历史事实**，
//	  不是本次调用成功与否。混在一个码里，「读到了但上趟红」与「压根没读到」就分不开了。
//
// ★ `--json` **不给字段** ⇒ 出全部字段（与 `gate show --json` 同一条理由：本命令的字段面是**闭集**
//
//	且恒全有值 ⇒ 不给字段没有歧义；给了字段就是投影 —— 未知字段 ⇒ 2 + stderr 列字段表）。
//
// ★ 只读：`ReadDir` / `Stat` / `ReadFile`，以及**一发** `bash <脚本> --list --json`（只读步表：
// 脚本在 `--list` 上直接 exit，不跑任何门）—— **不写不删不改**任何日志或结果表（跑完仓内件 sha
//
//	不变 —— 负控在 `cli_gate_results_test.go` 里）。
//
// ★ D05（2026-11-06）：本条命令的「步数」过去只说那一趟**记了几行** ⇒ 分不出「全跑完」与
// 「只跑了 1 步就收工」（选步趟 `--step … --only-step`、`--since` 或中途崩掉的趟，人面看起来
// 与全量趟一样）。现增：`已完成 M / 总 N 步`、`未完成 K 步`（**逐条列步名**），`--json` 增
// `steps_total` / `steps_done` / `steps_missing_count` / `steps_missing`（步名数组 · 恒为数组，
// 空 ⇒ `[]`）。
//
//	总 N 的真源 = **现读步表**（`gateFullStepNames` ⇒ `bash <脚本> --list --json` ⇒ 与 `gate ls`
//	同一枚 `pgsParseListJSON`，✗ 不另抄一份步名表）；已完成 M = 那一趟结果表记到的行数；
//	未完成 K = 步表里有、那一趟没记到的步名（保序 = 步表序）。
//	★ 步表读不到（公开树没有 `scripts/gates/**` / 机读面坏 / 一条都读不出）⇒ **不给数**
//	  （`steps_total = -1`、`steps_missing = []`、warnings 明写「判不了」），✗ 不印成「已完成 N / 总 N」
//	  那种看起来全绿的假数。本命令的退码**不因这条附加读数而变**（它判的是「读」）。
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// gateRunPrefix —— 脚本自己的默认日志目录前缀（逐字取自 `--outdir` 的缺省式：
// `${TMPDIR:-/tmp}/zerg-gates-$(date +%Y%m%d-%H%M%S)`）。
const gateRunPrefix = "zerg-gates-"

// gateResultsTSV —— 结果表的文件名（逐字取自脚本：`results = ${outdir}/results.tsv`）。
const gateResultsTSV = "results.tsv"

// gateResultsFields —— `--json` 的字段表（每条一行的五格：步名 / 状态 / 退码 / 耗时 / 日志路径）。
//
// ★ 2026-09-28（缺口 `GAP-20260928-194` · 门新鲜度闸 · 本枚）：再续**两格跑级只读字段**
// `worktree_fp` / `head` —— 「那一趟**当时**的工作树指纹」与「当时 HEAD」，随件是那一趟目录里的
// `freshness.json`（由 `gate run` 那一趟写，见 `gate_freshness.go`）。两格是**跑级**（整趟一个值），
// 在这里按行重复渲染（本命令的行面本来就是逐行投影；跑级值放行内 = 不必另开第二种渲染面）。
// 读不到随件 ⇒ 两格出空串（**不当绿也不编造**：人面上写「未记」）。
// ★ 缺口 `GAP-20260927-286`（P2 · 命令面）：再续**两格逐规则读数** `per_rule` / `examples` ——
//
//	门步（`check-doc-name`/`check-doc-meta` 一族）的**逐规则命中数**与**样例命中**过去只落在那一步
//	自己的日志正文里 ⇒ 消费者只能翻文本。两格取自**已经落盘的那一趟**（`results.tsv` 第 5 列 ⇒ 日志件，
//	本命令本来就是只读门）⇒ **不新增任何运行**；解析口径与 `gate run --step --json` 同一枚
//	`gateRunStepPerRule`（✗ 不另写第二份）。读不到 ⇒ 哨兵，✗ 不编数。
var gateResultsFields = []string{"step", "status", "rc", "secs", "log", "worktree_fp", "head", "per_rule", "examples"}

// gateResultsOptFields —— `gate results --json` 的**可选字段层**（`optFields`，与 `gate ls` / `code find`
// 的 `count` 同一体例）：登在出口白名单、点得出来，但**不进** `gateResultsFields`（那一份是文档/帮助
// 导出面的冻结字段表）⇒ 帮助面与命令页一行不动。★ 缺口 GAP-20260927-227（批⑤ · 2026-10-13）：
// `source`（本页读的是**哪一趟**产物 = 那一趟目录）。
var gateResultsOptFields = []string{"source"}

// gateResultsStatuses —— 状态列的四档闭集（逐字取自脚本 `_judge` 的四个出口）。
var gateResultsStatuses = []string{"PASS", "FAIL", "BLOCKED", "REPORT"}

// gateResultsRow —— 结果表的一行（五列逐字照抄，不翻译）。
type gateResultsRow struct {
	Status string
	Name   string
	RC     string
	Secs   string
	Log    string
}

func gateResultsFieldLegal(f string) bool {
	for _, ok := range gateResultsFields {
		if f == ok {
			return true
		}
	}
	// ★ 缺口 GAP-20260927-227（批⑤）：可选字段层同认（与 `gateLsFieldLegal` 同形 · 不另写第二份口径）。
	for _, ok := range gateResultsOptFields {
		if f == ok {
			return true
		}
	}
	return false
}

func gateResultsStatusLegal(s string) bool {
	for _, ok := range gateResultsStatuses {
		if s == ok {
			return true
		}
	}
	return false
}

// gateResultsPerRule —— 缺口 `GAP-20260927-286`：从**已经落盘的那一步日志**里取逐规则两格。
//
// 只读：一个 `os.ReadFile`（**不写不删不改**任何日志/结果表 —— 与件头「只读三件」同一条纪律）。
// 空路径 / 读不到 / 日志里没有这一形态 ⇒ 两格都写哨兵（`gateRunStepPerRule` 的同一枚
// `gateRunStepPerRuleMiss`），✗ 不编数、✗ 不当绿。解析**复用** `gateRunStepPerRule`
// （`family_gate_run_step.go`）⇒ 命令面只有**一份**解析口径。
func gateResultsPerRule(logPath string) (string, string) {
	p := strings.TrimSpace(logPath)
	if p == "" {
		return gateRunStepPerRuleMiss, gateRunStepPerRuleMiss
	}
	body, err := os.ReadFile(p)
	if err != nil {
		return gateRunStepPerRuleMiss, gateRunStepPerRuleMiss
	}
	return gateRunStepPerRule(string(body))
}

// gateResults —— `gate results [--last] [--dir <目录>] [--json <字段>]`。
func gateResults(inv *invocation, stdout, stderr io.Writer, root string) int {
	dir := strings.TrimSpace(inv.flagVal("--dir"))
	if dir != "" && inv.last {
		inv.setErr("usage", "both_sources", "两个来源不许混")
		fmt.Fprintf(stderr, "%s: `--last`（最近一趟）与 `--dir <目录>`（点名那一趟）是**两个来源** ⇒ 同给 = 用法错 2\n", progName)
		fmt.Fprintf(stderr, "口径：不猜谁优先 —— 猜错就报错那一趟\n")
		return exitUsage
	}
	if len(inv.args) > 0 {
		inv.setErr("usage", "extra_args", "多余位置参数")
		fmt.Fprintf(stderr, "%s: `gate results` 不收位置参数（那一趟由 `--last` / `--dir <目录>` 指）—— 多给了 %q\n", progName, inv.args[0])
		return exitUsage
	}
	// 字段面（**执行前判**）：不给字段 = 闭集全量（见文件头；与 `gate show --json` 同一条理由）。
	fields := inv.fields
	if len(fields) == 0 {
		fields = gateResultsFields
	}
	for _, f := range fields {
		if !gateResultsFieldLegal(f) {
			inv.setErr("usage", "json_field_unknown:"+f, fmt.Sprintf("未知字段 %q", f))
			return reportBadField(stderr, inv.path, f)
		}
	}

	scanned := 0
	if dir == "" {
		var ok bool
		var ferr error
		dir, scanned, ok, ferr = gateFindLiveRun()
		if ferr != nil {
			// laneEX：扫「最近一趟」时**读盘读不动**（临时目录读不到 / 候选结果表点不动）
			// ⇒ **不吞**（先例 `family_repo.go:155`：`git status` 跑不动 ⇒ 不给结论 8）——
			// 吞掉就会把「看不见」说成「没有那一趟」，更坏的是拿**更旧**那一趟冒充最近一趟。
			inv.setErr("blocked", "gate_runs_unreadable", ferr.Error())
			fmt.Fprintf(stderr, "%s: 找「最近一趟」时**读盘读不动** ⇒ 不给结论（退码 8）：%v\n", progName, ferr)
			fmt.Fprintf(stderr, "口径：「看不见」既不是绿、也不等于「没有那一趟」—— 不拿更旧的那一趟充数\n")
			return exitBlocked
		}
		if !ok {
			inv.setErr("blocked", "no_gate_run", "本机没有现成的门禁产物")
			fmt.Fprintf(stderr, "%s: **读不到那一趟** —— 找过 %d 个趟根（主根 %s ＋ 加宽面 `/tmp`、`/var/folders/**/T`、车道 `<家>/%s/*/tmp`）下所有 `%s*` 目录，没有一份带 %s 的 ⇒ 不给结论（退码 8）\n",
				progName, len(gateTempRoots()), os.TempDir(), gateLaneParentDefaultRel, gateRunPrefix, gateResultsTSV)
			fmt.Fprintf(stderr, "口径：「没回执」不是绿（与门⑬ 同一条）—— 要么先跑一趟（`zerg gate run`），要么用 `--dir <目录>` 点名\n")
			return exitBlocked
		}
	}
	tsv := filepath.Join(dir, gateResultsTSV)
	rows, bad, err := gateResultsReadTSV(tsv)
	if err != nil {
		inv.setErr("blocked", "results_unreadable", "结果表读不到")
		fmt.Fprintf(stderr, "%s: 读不到 %s（%v）⇒ 不给结论（退码 8）—— 那一趟的目录名 `--dir` 是否给对了？\n", progName, tsv, err)
		return exitBlocked
	}
	if len(rows) == 0 {
		inv.setErr("blocked", "results_empty", "结果表没有可判的行")
		fmt.Fprintf(stderr, "%s: %s 里**一行可判的都没有**（认不出的行 %d 条）—— 空转/写了半趟？⇒ 不给结论（退码 8）\n",
			progName, tsv, len(bad))
		return exitBlocked
	}
	counts := map[string]int{}
	for _, r := range rows {
		counts[r.Status]++
	}
	// ★ 门新鲜度闸（缺口 `GAP-20260928-194`）：这一趟**当时**的工作树指纹与 HEAD（随件只读）。
	fresh, freshErr := readGateFreshness(dir)
	fpOut, headOut := "", ""
	if freshErr == nil {
		fpOut, headOut = fresh.Fingerprint, fresh.Head
	}
	exit := gateResultsExitCode(counts)
	var warns []string
	if len(bad) > 0 {
		warns = append(warns, fmt.Sprintf("结果表里有 %d 行**认不出状态**（不是 %s 四档之一）⇒ 那几行没进计数，本条命令退 1（判不出不许当绿）：%s",
			len(bad), strings.Join(gateResultsStatuses, "/"), strings.Join(bad, "、")))
	}
	missing := []string{}
	for _, r := range rows {
		if r.Log == "" {
			continue
		}
		if _, err := os.Stat(r.Log); err != nil {
			missing = append(missing, r.Log)
		}
	}
	if len(missing) > 0 {
		warns = append(warns, fmt.Sprintf("结果表点名了 %d 个日志文件，其中 %d 个**不在了**（本命令只读，不删不改 —— 是别人挪走了）：%s",
			len(rows), len(missing), strings.Join(missing, "、")))
	}
	// ★ D05：「已完成 / 总 / 未完成」拆分（口径见件头 + `gateResultsStepSplitOf`）。
	split := gateResultsStepSplitOf(root, rows)
	if split.Note != "" {
		warns = append(warns, fmt.Sprintf("步表读不到（%s）⇒ 「已完成 / 总步数 / 未完成」**判不了**（✗ 不当全跑完；`steps_total=-1`）", split.Note))
	}
	if len(split.Extra) > 0 {
		warns = append(warns, fmt.Sprintf("结果表里有 %d 步**不在现读步表里**（步名改过 / 该步已退役 ⇒ 仍算进总数）：%s",
			len(split.Extra), strings.Join(split.Extra, "、")))
	}
	for _, w := range warns {
		inv.warnf("%s", w)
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
		inv.metaAddJSON("exit_code", fmt.Sprintf("%d", exit))
		// ★ D05：「已完成 / 总 / 未完成」四格（判不了 ⇒ `steps_total=-1`；`steps_missing` 恒为数组）。
		inv.metaAddJSON("steps_total", fmt.Sprintf("%d", split.Total))
		inv.metaAddJSON("steps_done", fmt.Sprintf("%d", split.Done))
		inv.metaAddJSON("steps_missing_count", fmt.Sprintf("%d", len(split.Missing)))
		inv.metaAddJSON("steps_missing", gateResultsJSONArray(split.Missing))

		if fpOut != "" || headOut != "" {
			inv.metaAddJSON("worktree_fp", fpOut)
			inv.metaAddJSON("head", headOut)
			inv.metaAddJSON("freshness_at", fresh.At)
		}
		if scanned > 0 {
			inv.metaAddJSON("runs_scanned", fmt.Sprintf("%d", scanned))
		}
		items := make([]map[string]string, 0, len(rows))
		for _, r := range rows {
			// ★ 缺口 `GAP-20260927-286`：逐规则两格从**这一行点名的那个日志件**（已落盘 · 只读）解析。
			perRule, examples := gateResultsPerRule(r.Log)
			items = append(items, map[string]string{
				"step": r.Name, "status": r.Status, "rc": r.RC, "secs": r.Secs, "log": r.Log,
				"worktree_fp": fpOut, "head": headOut,
				"per_rule": perRule, "examples": examples,
				// ★ 缺口 GAP-20260927-227（批⑤ · 2026-10-13）：`source` —— 本页读的是**哪一趟**产物（= 那一趟目录），
				//   与 `meta.run_dir`/`meta.results_tsv` 同源（✗ 不另算第二遍）。
				"source": dir,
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

	// ── 人面（人读四数 + 步数 + 总退码；非 PASS 逐条给日志路径 —— 要取证就去点它）──
	fmt.Fprintf(stdout, "那一趟：%s\n", dir)
	fmt.Fprintf(stdout, "结果表：%s（%d 行）\n", tsv, len(rows))
	fmt.Fprintf(stdout, "── 状态计数：PASS %d · FAIL %d · BLOCKED(不给结论) %d · REPORT(只报告) %d ──\n",
		counts["PASS"], counts["FAIL"], counts["BLOCKED"], counts["REPORT"])
	fmt.Fprintf(stdout, "步数 %d · 总退码 %d（脚本自己那条出口口径：有失败项 ⇒ 1；无失败项但有 BLOCKED ⇒ 2；全绿 ⇒ 0）\n",
		len(rows), exit)
	// ★ D05：已完成 / 总 / 未完成（总 = 现读步表；未完成**逐条列步名** —— 用户看得出哪几步没跑）。
	if split.Note != "" {
		fmt.Fprintf(stdout, "已完成 %d 步 · 总步数 / 未完成：**判不了**（步表读不到 ⇒ ✗ 不当全跑完；原因见 stderr 那条 warning）\n", split.Done)
	} else {
		fmt.Fprintf(stdout, "已完成 %d / 总 %d 步 · 未完成 %d 步（总 = 现读步表 %d 步 ∪ 结果表里不在步表的 %d 步；已完成 = 那一趟结果表记到的步数）\n",
			split.Done, split.Total, len(split.Missing), split.Total-len(split.Extra), len(split.Extra))
		if len(split.Missing) > 0 {
			fmt.Fprintf(stdout, "未完成步名（现读步表里有、那一趟结果表没记到 ⇒ 那一步**没跑**）：\n")
			for _, n := range split.Missing {
				fmt.Fprintf(stdout, "  %s\n", n)
			}
		}
	}

	// ★ 门新鲜度闸（缺口 `GAP-20260928-194`）：这一趟**当时**的工作树指纹与 HEAD（只读随件）。
	if fpOut == "" && headOut == "" {
		fmt.Fprintf(stdout, "工作树指纹（当时）：未记（这一趟没有 `%s` 随件 —— 本命令只读，不补写）· HEAD（当时）：未记\n", gateFreshnessFile)
	} else {
		fmt.Fprintf(stdout, "工作树指纹（当时）：%s\n", fpOut)
		fmt.Fprintf(stdout, "HEAD（当时）      ：%s（随件记于 %s）\n", headOut, fresh.At)
	}
	if counts["PASS"] != len(rows) {
		fmt.Fprintf(stdout, "非 PASS 逐条（状态 / 步名 / rc / 耗时 / 日志路径 —— 照抄结果表）：\n")
		for _, r := range rows {
			if r.Status == "PASS" {
				continue
			}
			fmt.Fprintf(stdout, "  %-7s %-46s rc=%-3s %-5s %s\n", r.Status, r.Name, r.RC, r.Secs, r.Log)
		}
	}
	fmt.Fprintf(stdout, "（本命令的退码判的是**读**：读通 0 · 结果表认不出状态 1 · 读不到 8 —— 那一趟自身的红绿在上面那两行，不在本命令的退码里）\n")
	for _, w := range warns {
		fmt.Fprintf(stderr, "%s: ⚠ %s\n", progName, w)
	}
	if len(bad) > 0 {
		return exitFail
	}
	return exitOK
}

// ── 趟根发现（GAP-20261004-05：只扫一个根 ⇒ 看不见别的 TMPDIR 下的趟）──────────────────────────

// gateRunRootsEnv —— 趟根「加宽面」的**注入缝**（测试/夹具用 · 生产不设）。
//
// 设了（含空串）⇒ 用它的值（`:` 分隔的多根）**替换**系统默认加宽面（`/tmp` ＋ macOS `/var/folders/**/T`）；
// 不设 ⇒ 用系统默认加宽面。★ 主根（本进程 `os.TempDir()`）**不受它影响** —— 那一条恒扫。
const gateRunRootsEnv = "ZERG_GATE_RUN_ROOTS"

// gateLaneRootsEnv —— **lane 临时根父目录**的注入缝（测试/夹具用 · 生产不设）。
//
// 缺省 `~/.hermes/cache/lanes`（即 `<家>/.hermes/cache/lanes`）；设了 ⇒ **替换**这个父目录
// （口径与 `gateRunRootsEnv` 同一条：给了就按给的来，✗ 两套并扫 —— 否则「隔离」在测试里做不到）。
// 父目录下**只认一层** `<lane>/tmp`（车道把 `$TMPDIR` 落在那里 · 见 `gateLaneTempRoots`）。
const gateLaneRootsEnv = "ZERG_GATE_LANE_ROOTS"

// gateLaneParentDefaultRel —— lane 父目录的缺省相对家路径（车道临时根 = `<它>/<lane>/tmp`）。
const gateLaneParentDefaultRel = ".hermes/cache/lanes"

// gateTempRoots —— 要扫的**全部趟根**（去重 · 稳定序）。
//
// 病（现读 2026-10-04 · `GAP-20261004-05`）：「趟」是**门进程**用它**自己的** `$TMPDIR` 建的
// （脚本 `--outdir` 缺省式 = `${TMPDIR:-/tmp}/zerg-gates-$(date +%Y%m%d-%H%M%S)`）⇒ 查询进程的
// `$TMPDIR` 与门进程的不一样时（实测：查询侧 `TMPDIR=~/.hermes/cache/laneB-tmp`、门侧 macOS 默认
// `/var/folders/<x>/<y>/T`），只认一个根就**看不见**真在跑的那一趟 ⇒ 有活趟却判「无活趟」。
//
// ★ 盲区（2026-11-05 · 车道）：子代理/车道把 `$TMPDIR` 落在 `<家>/.hermes/cache/lanes/<lane>/tmp`
// ⇒ 门在**别的车道**里跑出来的那一趟，既不在本进程 `$TMPDIR`、也不在 `/tmp` 或 `/var/folders/**/T`
// ⇒ 只扫那三处就**看不见它**（实测：probe 车道里最新那趟 --last 读不到，却拿 /var/folders 里更旧
// 一趟充数）。故默认面**再续 lane 面**：`lanes/*/tmp` 一层（✗ 不递归），按 results.tsv mtime 与
// 其它根一起挑最新。lane 面**恒加**（它不属 `gateRunRootsEnv` 那两处系统临时根），自己的注入缝是
// `gateLaneRootsEnv`。
func gateTempRoots() []string {
	out, seen := []string{}, map[string]bool{}
	add := func(d string) {
		d = strings.TrimSpace(d)
		if d == "" || seen[d] {
			return
		}
		seen[d] = true
		out = append(out, d)
	}
	add(os.TempDir())                               // 主根：本进程 `$TMPDIR`（测试置它 ⇒ 隔离）
	if v, ok := os.LookupEnv(gateRunRootsEnv); ok { // 注入缝：给了（含空串）⇒ 换掉默认加宽面
		for _, d := range strings.Split(v, ":") {
			add(d)
		}
	} else {
		add("/tmp")
		for _, d := range gateVarFoldersTempRoots() {
			add(d)
		}
	}
	// lane 面（2026-11-05）：`<家>/.hermes/cache/lanes/*/tmp` 一层 —— 子代理/车道把 `$TMPDIR`
	// 落在那里 ⇒ 别的车道里跑的门趟次只有扫到这里才看得见。恒加（不随 `gateRunRootsEnv` 关掉）。
	for _, d := range gateLaneTempRoots() {
		add(d)
	}
	return out
}

// gateLaneTempRoots —— 车道临时根：`<父>/<lane>/tmp`（**只认一层** · 稳定序 · 读不动就静默跳）。
//
// 有界：只 `ReadDir` 父（拿车道名）＋ 每条车道 `Stat` 一个 `tmp`；✗ 不进车道内部递归、✗ 跟符号
// 链接建面。父目录是加宽扫面、不是硬依赖 ⇒ 读不到（非本机 / 没装车道）返回空、**不报错**
// （与 `gateVarFoldersTempRoots` 同一条口径：加宽面读不动不把主根升成整体判不出）。
func gateLaneTempRoots() []string {
	parent := strings.TrimSpace(os.Getenv(gateLaneRootsEnv))
	if parent == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		parent = filepath.Join(home, filepath.FromSlash(gateLaneParentDefaultRel))
	}
	lanes, err := os.ReadDir(parent)
	if err != nil {
		return nil
	}
	out := []string{}
	for _, l := range lanes {
		if !l.IsDir() {
			continue
		}
		t := filepath.Join(parent, l.Name(), "tmp")
		if st, err := os.Stat(t); err == nil && st.IsDir() {
			out = append(out, t)
		}
	}
	sort.Strings(out)
	return out
}

// gateVarFoldersTempRoots —— macOS 每用户临时根 `/var/folders/<xx>/<yyy…>/T`（可多个），稳定序。
// 非 macOS / 该树不可读 ⇒ 返回空（这是**加宽**扫面、不是硬依赖，故不报错）。
func gateVarFoldersTempRoots() []string {
	lvl1, err := os.ReadDir("/var/folders")
	if err != nil {
		return nil
	}
	out := []string{}
	for _, a := range lvl1 {
		if !a.IsDir() {
			continue
		}
		pa := filepath.Join("/var/folders", a.Name())
		lvl2, err := os.ReadDir(pa)
		if err != nil {
			continue
		}
		for _, b := range lvl2 {
			if !b.IsDir() {
				continue
			}
			t := filepath.Join(pa, b.Name(), "T")
			if st, err := os.Stat(t); err == nil && st.IsDir() {
				out = append(out, t)
			}
		}
	}
	sort.Strings(out)
	return out
}

// gateRunDirsAll —— 全部趟根下的 `zerg-gates-*` 目录（去重 · 稳定序）。
//
// 读盘错误的口径**保持**原 `gateResultsFindLast` 的承诺（「不吞」）：
//   - 主根（`os.TempDir()`）读不动 ⇒ 原样带上去（连「有没有那一趟」都看不见）；
//   - 加宽根不在盘上（如非 macOS 无 `/var/folders`）或读不动 ⇒ 跳过 —— 加宽面读不动不把
//     「主根明明读得到」升成整体判不出。
func gateRunDirsAll() ([]string, error) {
	roots := gateTempRoots()
	dirs, seen := []string{}, map[string]bool{}
	for i, root := range roots {
		ents, err := os.ReadDir(root)
		if err != nil {
			if i == 0 && !os.IsNotExist(err) {
				return nil, fmt.Errorf("读不到临时根 %s：%w", root, err)
			}
			continue
		}
		for _, e := range ents {
			if !e.IsDir() || !strings.HasPrefix(e.Name(), gateRunPrefix) {
				continue
			}
			p := filepath.Join(root, e.Name())
			if seen[p] {
				continue
			}
			seen[p] = true
			dirs = append(dirs, p)
		}
	}
	sort.Strings(dirs)
	return dirs, nil
}

// gateRunCandidate —— 一趟「真有 `results.tsv`」的候选（结果表 mtime 用于挑最新）。
type gateRunCandidate struct {
	dir string
	t   time.Time
}

// gateRunCandidates —— 全部趟根下的候选趟，按结果表 mtime **降序**（最新在前）。
// 错误口径同 `gateRunDirsAll` ＋ 原有「候选结果表点不动 ⇒ 不静默跳过」（跳过 = 拿更旧那趟冒充最新）。
func gateRunCandidates() ([]gateRunCandidate, error) {
	dirs, err := gateRunDirsAll()
	if err != nil {
		return nil, err
	}
	cands := []gateRunCandidate{}
	for _, p := range dirs {
		st, err := os.Stat(filepath.Join(p, gateResultsTSV))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("点不动候选结果表 %s：%w", filepath.Join(p, gateResultsTSV), err)
		}
		cands = append(cands, gateRunCandidate{dir: p, t: st.ModTime()})
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].t.After(cands[j].t) })
	return cands, nil
}

// gateRootNewestCandidate —— 某一根下最新的候选趟（有 `results.tsv` 的 `zerg-gates-*`，按结果表 mtime）。
func gateRootNewestCandidate(root string) (string, bool) {
	ents, err := os.ReadDir(root)
	if err != nil {
		return "", false
	}
	best := ""
	var bestT time.Time
	for _, e := range ents {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), gateRunPrefix) {
			continue
		}
		p := filepath.Join(root, e.Name())
		st, err := os.Stat(filepath.Join(p, gateResultsTSV))
		if err != nil {
			continue
		}
		if best == "" || st.ModTime().After(bestT) {
			best, bestT = p, st.ModTime()
		}
	}
	return best, best != ""
}

// gateLockRecordedPid —— 锁件**正文**记的 pid（只读 · 只解析 · 不做 flock 探针、不做 lstart 校验）。
//
// 给 `gateRootLiveHolder` 的便宜预筛用：正文里没有 pid / 读不到 ⇒ 后面那套三合一探针
// （flock ＋ pid 活 ＋ lstart 对）无论怎样都判不活（`Held=="yes"` 要求锁件正文可读且 pid 命中门表）。
func gateLockRecordedPid(path string) (int, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	var l gateLockInfo
	l.parseHolder(string(b)) // 与 `gateLockReadPath` 同一枚解析（✗ 不另写方言）
	if l.Pid <= 0 {
		return 0, false
	}
	return l.Pid, true
}

// gateRootLiveHolder —— 这一趟所在的根里有没有**活的**单实例持锁者（门进程）。
//
// 门脚本把持锁者落在 `${TMPDIR}/zerg-gate-instance/gate-run.lock`（`$ZERG_GATE_LOCK_DIR` 置位时
// 落在那里），趟目录也在**同一个**根下 ⇒ 由趟目录反推根、读它的锁。
//
// ★ P1（2026-10-27）两处修正：
//
//	① **路径**：修前硬编码 `filepath.Join(root, "zerg-gate-instance", gateInstanceLockFile)`
//	   ⇒ 设了 `ZERG_GATE_LOCK_DIR` 时读的**不是那把锁**（沙箱/多仓共用同一个 `TMPDIR` 时等于读
//	   **别人**那把 · 实测 E5(2)：env 里写的是死 pid 99999，却从 `<TMPDIR>` 读出别人的 66268）。
//	   现在统一走 `gateLockPathForRunRoot(root)`（与 `gateInstanceLockPath()` 同源，**不另造解算**）。
//	② **判据**：修前只验「锁件里的 pid 在**门表**里」⇒ 不验 flock、不验 lstart、不验是不是**这一趟**
//	   （吃 PID 重用）。现在验三合一（`gateLockReadPath().trusted()`）＋ 门表点名校验
//	   （「pid 活」不足以说「它是**门**进程」）。
func gateRootLiveHolder(dir string, gate map[int]gateProc) (int, bool) {
	root := filepath.Dir(dir)
	if newest, ok := gateRootNewestCandidate(root); !ok || newest != dir {
		return 0, false
	}
	path := gateLockPathForRunRoot(root)
	// 便宜预筛（2026-11-05 · lane 面随动）：车道面把趟根从个位数推到上千（实测 1829 条车道 ·
	// 406 个带结果的趟根），而**陈旧**锁件在每个根里都留着一份 ⇒ 逐根走三合一探针（flock ＋
	// lstart 要 fork `ps`）会让 `--last` 随车道数线性变慢（实测 +0.55s / 406 根）。
	// 正文记的 pid 不在门表里 ⇒ 后面的三合一**不可能**判活（原判据本来就要求 `gate[lk.Pid]` 命中），
	// 故先读这一个小件筛掉；✗ 不放宽任何一条判活判据（结果与筛前逐字相同）。
	pid, ok := gateLockRecordedPid(path)
	if !ok {
		return 0, false
	}
	if _, isGate := gate[pid]; !isGate {
		return 0, false
	}
	lk := gateLockReadPath(path)
	if !lk.trusted() { // flock 现读 held ∧ 持锁 pid 活 ∧ lstart 对（挡残件与 PID 重用）
		return 0, false
	}
	if _, isGate := gate[lk.Pid]; !isGate { // 持锁者还得是**门**进程（pid 活 ≠ 它在跑门）
		return 0, false
	}
	return lk.Pid, true
}

// gateRunDirIsLive —— 这一趟是不是「活」的：门进程命令行点名它（`--outdir` / 目录串），
// 或它的根里有活的持锁者且它是该根下最新候选。
func gateRunDirIsLive(dir string, gate map[int]gateProc) bool {
	if _, ok := gateProgressProcForDir(gate, dir); ok {
		return true
	}
	_, ok := gateRootLiveHolder(dir, gate)
	return ok
}

// gateResultsFindLast —— 最近一趟的日志目录：扫**全部趟根**下所有 `zerg-gates-*`，取 `results.tsv`
// 的 mtime 最新的那一份。返回（目录 · 扫过几份 · 找没找到 · 读盘错）。
//
// laneEX：扫的这一路上**两个 `err` 都不吞**（先例 `family_repo.go:155`：跑不动 ⇒ 不给结论 8）：
//
//	① 主临时根 `ReadDir` 报错 ⇒ 连「有没有那一趟」都看不见 ⇒ **逐字带上去**（原来一并吐成
//	  「没有一份带 results.tsv 的」—— 把「看不见」说成了「没有」，成因被吞）；
//	② 候选目录的 `results.tsv` `Stat` 报错：**只有「不存在」才算「不是一趟」**（跑了半趟/已清走），
//	  其余成因（权限/IO）**不许静默跳过** —— 跳过 = 拿**更旧**那一趟冒充「最近一趟」，
//	  于是「那一趟红了」被报成更旧那趟的绿（本命令退码判的是读，人不看 stderr 就看不出来）。
func gateResultsFindLast() (string, int, bool, error) {
	cands, err := gateRunCandidates()
	if err != nil {
		return "", 0, false, err
	}
	if len(cands) == 0 {
		return "", 0, false, nil
	}
	return cands[0].dir, len(cands), true, nil
}

// gateFindLiveRun —— 【优选有活趟】在**全部趟根**里挑一趟「活」的（见 `gateRunDirIsLive`，按结果表
// mtime 降序先撞先得）；一趟活的都没有 ⇒ 退回 `gateResultsFindLast`（最新写入）。
//
// 为什么要有这一条：真在跑的那趟可能正卡在一个长步里（只写它自己的 `NN-*.log`、暂不动 `results.tsv`）
// ⇒ 单看「结果表最新」可能被**另一个根**里刚收工的一趟顶掉；故「活」优先于「新」。
func gateFindLiveRun() (string, int, bool, error) {
	cands, err := gateRunCandidates()
	if err != nil {
		return "", 0, false, err
	}
	if len(cands) == 0 {
		return "", 0, false, nil
	}
	if gate, ok := gateReapScan(); ok {
		for _, c := range cands {
			if gateRunDirIsLive(c.dir, gate) {
				return c.dir, len(cands), true, nil
			}
		}
	}
	return cands[0].dir, len(cands), true, nil
}

// gateResultsReadTSV —— 读结果表：返回（可判的行 · 认不出的行号 · 读文件错）。
// 行形逐字照抄脚本 `run_step` 的落盘式：`状态 \t 步名 \t rc \t 耗时 \t 日志路径`。
func gateResultsReadTSV(tsv string) ([]gateResultsRow, []string, error) {
	b, err := os.ReadFile(tsv)
	if err != nil {
		return nil, nil, err
	}
	rows := []gateResultsRow{}
	bad := []string{}
	for i, ln := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		parts := strings.Split(ln, "\t")
		if len(parts) < 5 || !gateResultsStatusLegal(parts[0]) {
			bad = append(bad, fmt.Sprintf("第 %d 行", i+1))
			continue
		}
		rows = append(rows, gateResultsRow{
			Status: parts[0], Name: parts[1], RC: parts[2], Secs: parts[3], Log: parts[4],
		})
	}
	return rows, bad, nil
}

// gateResultsExitCode —— 那一趟的**总退码**（重算，不是读出来的 —— 结果表里不记它）。
// 判据逐字对齐脚本的 `_exit_rc`：有失败项 ⇒ 1；无失败项但有 BLOCKED ⇒ 2；全绿 ⇒ 0
// （REPORT「只报告」不进这三档：它既不是错也不是没结论 ⇒ 不影响退码）。
func gateResultsExitCode(counts map[string]int) int {
	if counts["FAIL"] != 0 {
		return 1
	}
	if counts["BLOCKED"] != 0 {
		return 2
	}
	return 0
}

// ── 已完成 / 未完成拆分（D05 · 2026-11-06）──────────────────────────────────────────────────
//
// 口径见件头「★ D05」：总步数的真源 = **现读步表**（复用 `gateFullStepNames` ⇒ 与 `gate ls`
// 同一枚机读面 · ✗ 不另抄一份步名表），已完成 = 那一趟结果表记到的行数，未完成 = 差集（保序）。
//
//	★ `Total = -1` = **判不了**（步表读不到）：✗ 不许折成 0、✗ 不许折成 `Done`（那会把
//	  「没跑完」印成「全跑完」）。`Note` 带原因，调用方写进 warnings。
//	★ 结果表里有、现读步表里没有的步名（步名改过 / 该步已退役 / 夹具步表对不上）记进 `Extra`：
//	  它们**跑过**，故并进 `Total`（否则会印出「已完成 5 / 总 2」这种自相矛盾的数）。
type gateResultsStepSplit struct {
	Total   int      // 现读步表 ∪ 结果表步名（判不了 ⇒ -1）
	Done    int      // 那一趟结果表记到的步数（一步一行 ⇒ 记到 = 那一步跑完过）
	Missing []string // 步表里有、那一趟没记到（= 没跑 · 保序 = 步表序）
	Extra   []string // 结果表里有、现读步表里没有（跑过但已不在步表）
	Note    string   // 判不了的原因（空 = 判得出）
}

// gateResultsSelfTestSuffix —— 脚本在**单步自检档**给步名追的那截尾巴（`precommit-gates.sh`
// 第 5946 行逐字；全表只此一处改 `STEP_NAME`）。不带它 ⇒ 自检趟会被判成「那一步没跑」，
// 且尾巴本身被算成「不在步表里的第 N+1 步」—— 两头都错。故按「那一步**本人**」计入已完成。
const gateResultsSelfTestSuffix = " —— 该门脚本自检（--self-test）"

// gateResultsStepSplitOf —— 算一趟的「已完成 / 总 / 未完成」。只读：步表一发 `--list --json`，
// 结果表已在调用方读好（✗ 不重读）。
func gateResultsStepSplitOf(root string, rows []gateResultsRow) gateResultsStepSplit {
	sp := gateResultsStepSplit{Total: -1, Done: len(rows), Missing: []string{}, Extra: []string{}}
	declared, err := gateFullStepNames(root)
	if err != nil {
		sp.Note = err.Error()
		return sp
	}
	ran := make(map[string]bool, len(rows))
	for _, r := range rows {
		// 自检档的尾巴**归那一步本身**（✗ 另立一条「步表外的第 N+1 步」）。
		if base, ok := strings.CutSuffix(r.Name, gateResultsSelfTestSuffix); ok && base != "" {
			ran[base] = true
			continue
		}
		ran[r.Name] = true
	}
	seen := make(map[string]bool, len(declared))
	declaredN := 0
	for _, n := range declared {
		if n == "" || seen[n] { // 步表里同名重复 ⇒ 只算一步（✗ 让总数虚高）
			continue
		}
		seen[n] = true
		declaredN++
		if !ran[n] {
			sp.Missing = append(sp.Missing, n)
			continue
		}
		delete(ran, n) // 已在步表里对上的 ⇒ 从「跑了但不在步表」里摘掉
	}
	extra := make([]string, 0, len(ran))
	for n := range ran {
		extra = append(extra, n)
	}
	sort.Strings(extra) // 稳定序（map 遍历无序 ⇒ 不许直接吐）
	sp.Extra = extra
	sp.Total = declaredN + len(extra)
	return sp
}

// gateResultsJSONArray —— `steps_missing` 的机读形态：**恒为数组**（空 ⇒ `[]`，✗ `null`、
// ✗ 字段缺席 —— 消费者不必先判这一格在不在；`metaAddStrings` 会吞空数组，故不走它）。
func gateResultsJSONArray(names []string) string {
	parts := make([]string, 0, len(names))
	for _, n := range names {
		parts = append(parts, jstr(n))
	}
	return "[" + strings.Join(parts, ",") + "]"
}
