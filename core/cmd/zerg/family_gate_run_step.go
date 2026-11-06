// family_gate_run_step.go —— `zerg gate run --step <步名>` 的**机器面**（缺口-命令面 §三 `C3` ·
// §十一「P0 之外但今天也撞到的」头条 · 2026-09-21）。
//
// 为什么要有它：D3 当时的实测是「定位一件事只能整档跑」—— `--scope devdocs` 4 步、默认档 60 步，
// 改一道门要等整档；单门自检只能手搓 `python3 scripts/gates/check-error-kinds.py --self-test`（17 行）。
//
// 本件只补五格，执行面一个字都没搬进来：
//
//	① **步名逐字校验**（执行前判）：真源 = 脚本自己的 `add_step` 行（`parseAddSteps`，与 `gate explain`
//	   同一份解析）。未知名 ⇒ 退 2 并给「最像的合法输入」（K14 第三件 · 与 `agent` 族**同一方言**）；
//	   重名（歧义）⇒ 退 2。它只在**跑之前**判，不改任何脚本退码。
//	② `--json <字段>`：给这一步的判决出一份**契约形状**的包封。
//	③ `--step <步名> --verify-live`：单步**只读复核**的正门 —— 把那只旗标**逐字透传给那一步的
//	   命令串**（不是自举件；后者不认识它 ⇒ 现读 rc=2），退码原样转出（见件末 `gateRunStepLiveVerify`）。
//	④ `--step <步名> --show-log`：单步档**步内读数**的手敲正门（缺口 `GAP-20260928-28`）—— 真跑那一步
//	   后，把**那一步自己的**日志正文（真源 = 脚本的 `results.tsv` 第 5 列）**原样**打到 stdout
//	   （见件末 `gateRunStepShowLog`）。
//	⑤ `--step <步名> -- <只读旗标>…`：**显式**透传门（缺口 `GAP-20260927-276`）—— `--` 之后的
//	   旗标逐枚核**只读白名单**（`gateRunStepReadonlyFlags` · 逐字列举 · ✗ 不得通配），命中者与 ③
//	   同一条路径**逐字附到那一步的命令串**上；不在表内（写面/危险档，如 `--apply`）⇒ 仍退 2 拒执
//	   （见 `gateRunStepPassthroughFlags`）。无 `--` 时一个字节不改（未知旗标照旧退 2）。
//
// 为什么不把执行也搬进来（`gate.go` 的「只转发、不翻译」）：步骤表住在脚本里，**唯一真源**在那边——
// 命令面自己再跑一遍就等于另写一份步骤表（`G1-a` 明令禁止）。所以执行永远是
// `bash scripts/gates/precommit-gates.sh --step <步名> [--self-test] [--outdir <目录>]`，
// 命令面只是**转出它的退码**（连异常码也不改写）与**把它的报告照原样给人看**。
//
// 为什么 `--json` 必须由命令面出（而不是退给脚本自己拼）：包封形状（六键 · `items` 恒数组 · `kind`
// 单数 CamelCase）是 §九 M6 的**命令面契约**，让每个被包的脚本各写一份 JSON 就是把契约抄成 N 份。
// 判决本身仍是脚本的（命令面逐格读 `results.tsv`，不自己判 PASS/FAIL）。
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/contract"
)

// gateRunStepFields —— `gate run --step … --json` 的全部字段（K1：机器面先定）。
//
// ★ 2026-10-10（缺口 `GAP-20260927-286`）：补 `per_rule` / `examples` 两格 —— 门步
// （`check-doc-name`/`check-doc-meta` 一族）的**逐规则命中数**与**样例命中**过去只落在
// 那一步的日志正文里 ⇒ 消费者只能翻文本。本表是**族件变量**（`main.go` 的 `gate run` 命令
// 树用 `fields: gateRunStepFields` 引用它）⇒ 加格**不动 `main.go`**（登记面/帮助面同源随动）。
var gateRunStepFields = []string{"step", "scope", "mode", "verdict", "rc", "secs", "log", "outdir", "log_body", "per_rule", "examples"}

// normStepName —— 步名**归一**（★ 2026-10-01 · 缺口 `GAP-20261001-31`）：只做「去掉全部反斜杠」，
// 与**权威面同一串空间** —— 脚本自己的 `filter_step` / `step_decl_count` 就是这么比的
// （`want="${want//\\/}"`，两处注释明写这是「带反斜杠」与「不带反斜杠」两种输入的归一）。
//
// 为什么必须有它（现读实测 · 两态）：脚本里有 4 条步名的声明把反引号与美元符写成**转义形态**
// —— bash 采表（双引号展开）后是**不带反斜杠**的运行期形态，也就是 `zerg gate ls` / `--list`
// 打出来的那一形态；而本命令面走的 `parseAddSteps`→`addStepUnescape` **只**还原 `\"` 与 `\\`
// ⇒ 两个串空间不等 ⇒ `--list` 打出来的名字在机器面（`--json`/`--show-log`/`--verify-live`）
// 被逐字判成「步名不存在」退 2（机器面读数对这几步**不可用** · 与脚本面 rc=0 自相矛盾）。
// 对不含反斜杠的名字（其余 200 条）去掉反斜杠是**恒等** ⇒ 既有形态逐字节不变。
func normStepName(s string) string { return strings.ReplaceAll(s, "\\", "") }

// gateRunStepJSON —— 单步档的机器面（人面仍由脚本原样给出，走 stderr）。
//
// 退码口径（缺口 `GAP-20260928-152` · 2026-10-23 起可分）：
// **命令面自己的用法错 ⇒ 2**（执行前判：缺步名 / 步名不在 / 歧义 / `--json` 不给字段）；
// **脚本的码**：0 全绿 / 1 有失败项照旧逐字转出，脚本的 `2`（= **不给结论**）归命令面 `8`（`gate.go`
// 的 `gateScriptRC` —— 唯一一处归一）⇒ 「参数写错（2）」与「脚本自身不给结论（8）」不再同码。
func gateRunStepJSON(inv *invocation, stdout, stderr io.Writer, root, script string, tail []string) int {
	// K2（§4.1）：给了 `--json` 但不给字段 ⇒ 退码由 `requireFields` **取自退码表**回（`K2` 归一后 = 用法错 2），
	// stdout 0 字节（与 `requireFields` 同一口径）。
	if len(inv.fields) == 0 {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
	}
	name, outdir, hasOutdir := "", "", false
	// `--json <字段>` 是**命令面**的旗标：透传给被包的脚本会被它当未知参数拒掉（rc=2）——
	// 这里逐枚剔掉它（含它的值），脚本收到的是它本来就认识的旗标。
	scriptTail := make([]string, 0, len(tail))
	for i := 0; i < len(tail); i++ {
		a := tail[i]
		if a == "--json" {
			i++ // 连同它的值一起丢掉
			continue
		}
		if strings.HasPrefix(a, "--json=") {
			continue
		}
		// 缺口 `GAP-20261002-15`（2026-10-02）：`--cancel-on-interrupt` 与 `--json` 同档 ——
		//   它喂给 **zerg 自己**（`wantsCancelOnInterrupt` 扫真 `os.Args`），自举件不认识它
		//   （透传 ⇒ 被当未知参数 ⇒ rc=2）。剔掉它**不影响取消**：handler 读的是 `os.Args`。
		if a == "--cancel-on-interrupt" || a == "--cancel-on-interrupt=true" {
			continue
		}
		scriptTail = append(scriptTail, a)
	}
	for i := 0; i < len(scriptTail); i++ {
		switch scriptTail[i] {
		case "--step":
			if i+1 < len(scriptTail) {
				name = scriptTail[i+1]
			}
		case "--outdir":
			if i+1 < len(scriptTail) {
				outdir, hasOutdir = scriptTail[i+1], true
			}
		}
	}
	if strings.TrimSpace(name) == "" {
		inv.setErr("usage", "missing_step_name", "`--json` 只在单步档上有面")
		fmt.Fprintf(stderr, "%s: `gate run --json` 只在**单步档**（`--step <步名>`）上有面 —— 全档的判决面是脚本自己的报告\n", progName)
		fmt.Fprintf(stderr, "例：%s gate run --step '门⑤ 命令面 error.kind 闭集 + 命名纪律（阻断）' --json %s\n",
			progName, strings.Join(gateRunStepFields[:3], ","))
		return exitUsage
	}

	// ① 步名逐字校验（**执行前判**）：真源 = 脚本自己的 add_step 行，不另抄一份表。
	src, err := os.ReadFile(script)
	if err != nil {
		inv.setErr("blocked", "gate_script_unreadable", "门禁脚本读不到")
		fmt.Fprintf(stderr, "%s: 读不到门禁脚本 %s（%v）⇒ 不给结论（退码 8）\n", progName, gateScriptRel, err)
		return exitBlocked
	}
	decls := parseAddSteps(string(src))
	want := normStepName(name)
	hits := []gateStepDecl{}
	for _, d := range decls {
		if normStepName(d.Name) == want {
			hits = append(hits, d)
		}
	}
	if len(hits) == 0 {
		inv.setErr("usage", "step_absent", "步名不存在")
		fmt.Fprintf(stderr, "%s: 步骤名 %q **逐字**找不到（现读脚本里的 add_step 行 %d 条）⇒ 退码 2\n", progName, name, len(decls))
		if s := nearestSteps(decls, name, 1); len(s) > 0 {
			fmt.Fprintf(stderr, "最像的合法输入: %s\n", s[0])
		}
		for _, s := range nearestSteps(decls, name, 3) {
			fmt.Fprintf(stderr, "  候选：%s\n", s)
		}
		gateStepQuoteHint(stderr, name)
		return exitUsage
	}
	if len(hits) > 1 {
		inv.setErr("usage", "step_ambiguous", "步名歧义")
		fmt.Fprintf(stderr, "%s: 步骤名 %q 在脚本里出现 %d 次 ⇒ **歧义**（判据要一个答案 · 退码 2）：\n", progName, name, len(hits))
		for _, d := range hits {
			fmt.Fprintf(stderr, "  %s:%d  scope=%s mode=%s\n", gateScriptRel, d.Line, d.Scope, d.Mode)
		}
		return exitUsage
	}
	d := hits[0]

	// ② 日志目录：`--outdir` 给了就用它，没给就命令面指定一个 —— 因为要按它**读回** results.tsv。
	//   读不回来时**不许编数**：字段值一律写「（读不到）」并在 stderr 说明。
	if !hasOutdir {
		// ★ 2026-09-27（缺口 `GAP-20260927-432`）：原来按**秒级**时间戳自建 + `MkdirAll` 复用同名目录
		//   ⇒ 同一秒内两次运行**共用同一处** results.tsv，后一次会把前一次的判决读成自己的
		//   （**陈旧判决回读** ⇒ 脚本这一轮没落表时「不许当绿」被旧表绕开）。
		//   改成 `MkdirTemp`：名字前缀带**纳秒**时间戳（给人看的时序），后缀由它加一段随机串，且
		//   **原子新建** —— 目录必是**本次调用新建的空目录** ⇒ 这一轮没落表就一定读不回（不依赖 mtime
		//   一类的脆判据，也不与任何旧目录重名）。给了 `--outdir` 的调用方完全不受影响（这一支不走）。
		prefix := "zerg-gate-step-" + time.Now().Format("20060102-150405.000000000") + "-"
		base, mkErr := os.MkdirTemp(os.TempDir(), prefix+"*")
		if mkErr != nil {
			inv.setErr("failed", "outdir_unwritable", mkErr.Error())
			fmt.Fprintf(stderr, "%s: 建不了日志目录（%s*）：%v ⇒ 不给结论（退码 8）\n",
				progName, filepath.Join(os.TempDir(), prefix), mkErr)
			return exitBlocked
		}
		defer os.RemoveAll(base) // ★ 自回收（缺口 `GAP-20261001-58`：本目录是命令面**自建**的临时日志目录、只用于本轮读回 results.tsv ⇒ 没用 `--outdir` 时函数返回即清；给了 `--outdir` 的调用方不受影响）
		outdir = base
		tail = append(tail, "--outdir", outdir)
		scriptTail = append(scriptTail, "--outdir", outdir)
	}

	// ③ 单实例闸（缺口 `GAP-20260927-214`）：拿不到就**不跑**（退码 2 + 点名持锁者）。
	lock, lrc := gateRunAcquireInstance(d.Name, stderr)
	if lrc != exitOK {
		inv.setErr("usage", "gate_run_concurrent", "已有在飞的门跑")
		return lrc
	}
	defer lock.release()
	// ③ 真跑那一步（执行面 = 脚本自己；命令面只转出退码）。
	cmd := armChildGroup(exec.Command("bash", append([]string{script}, scriptTail...)...))
	cmd.Dir = root
	// ★ 门槛（件①）：本进程已在外层拿同一把 flock ⇒ 把「已持锁」标记交给子脚本，防双锁假红。
	cmd.Env = append(os.Environ(), "ZERG_GATE_LOCK_HELD=1")
	cmd.Stdin = os.Stdin
	var human bytes.Buffer
	cmd.Stdout = &human // 人面（脚本的报告）先收着，稍后原样转到 stderr —— stdout 只留机器面
	cmd.Stderr = stderr
	runningChild = cmd
	err = cmd.Run()
	runningChild = nil
	rc := exitOK
	if ee, ok := err.(*exec.ExitError); ok {
		// ★ 缺口 `GAP-20260928-152`：脚本的 `2` = **不给结论**，命令面的 `2` 只给用法错 ⇒
		//   走唯一那处归一（`gate.go` 的 `gateScriptRC`：脚本 2 ⇒ 8）。其余正码逐字转出。
		rc = gateScriptRC(ee.ExitCode(), stderr)
	} else if err != nil {
		fmt.Fprintf(stderr, "%s: 跑不动门禁脚本：%v\n", progName, err)
		return exitFail
	}
	_, _ = io.Copy(stderr, &human)

	// ④ 判决从脚本自己的结果表读回（不自己判）。
	row := map[string]string{
		// ★ 2026-10-01（缺口 `GAP-20261001-31`）：`step` 报**归一后**的名字（= 权威面 `--list` /
		//   results.tsv 打出来的那一形态）—— 直接报 `d.Name` 会让带反斜杠的那 4 步在机器面报出
		//   一个与 `--list`/`zerg gate ls` **不同**的串（读音与实际不一致）；对不含反斜杠的步是恒等。
		"step": normStepName(d.Name), "scope": d.Scope, "mode": d.Mode, "outdir": outdir,
		"verdict": "（读不到：脚本没落结果表）", "rc": "（读不到）", "secs": "（读不到）", "log": "（读不到）",
		"log_body": "（读不到：脚本没落结果表）",
	}
	if body, rerr := os.ReadFile(filepath.Join(outdir, "results.tsv")); rerr == nil {
		for _, ln := range strings.Split(strings.TrimRight(string(body), "\n"), "\n") {
			f := strings.Split(ln, "\t")
			if len(f) < 5 {
				continue
			}
			row["verdict"], row["rc"], row["secs"], row["log"] = f[0], f[2], f[3], f[4]
			break
		}
	} else {
		fmt.Fprintf(stderr, "%s: 结果表读不到（%s）：%v ⇒ 这一格的判决**不给结论**（不许当绿）\n",
			progName, filepath.Join(outdir, "results.tsv"), rerr)
	}
	// ⑤ 门步**自己的 stdout 正文**（判据件的自检正文/逐格读数）从那一格日志件读回：
	//   结果表的第 5 列就是这一步的日志件绝对路径（脚本「一步一文件」），命令面只**原样读回**，
	//   不截断、不另拼一份报告 —— 读不到就写「（读不到）」并在 stderr 点名（不许编数）。
	if lp := strings.TrimSpace(row["log"]); lp != "" && !strings.HasPrefix(lp, "（读不到") {
		if body, lerr := os.ReadFile(lp); lerr == nil {
			row["log_body"] = string(body)
		} else {
			row["log_body"] = "（读不到）"
			fmt.Fprintf(stderr, "%s: 步骤日志件读不到（%s）：%v ⇒ `log_body` 写「（读不到）」（不许编格数）\n",
				progName, lp, lerr)
		}
	}
	// ⑥ 缺口 `GAP-20260927-286`（P2 · 命令面）：`gate run --json` 面补 `per_rule` 与 `examples` ——
	//   门步（`check-doc-name`/`check-doc-meta` 一族）的**逐规则命中数**与**样例命中**只在**那一步自己的
	//   日志正文**里（= `log_body` 的真源，上一段已读回）⇒ 过去消费者只能翻文本。本处从那正文解析出两格：
	//   `per_rule` = `{"N2":8,…}`（规则号 ⇒ 命中数）· `examples` = `{"N2":["…"],…}`（规则号 ⇒ 样例行）。
	//   口径：日志里没有这一形态 ⇒ 两格写「（读不到…）」哨兵（与 `verdict`/`log_body` 同一条纪律 · 不许编数）。
	row["per_rule"], row["examples"] = gateRunStepPerRule(row["log_body"])
	// ★ 缺口 `GAP-20260927-430`（P1 · 命令面）：机器面**不印可变路径** —— `outdir`/`log` 两格印的是
	//   日志目录（**调用方给的** `--outdir` 或命令面**自建**的临时目录）⇒ 目录名（含本机 TMPDIR 段 ·
	//   名字长短）漏进 stdout，同一 argv 换个目录名 / 换个 TMPDIR 形态就换一串字节，矩阵格与字节型
	//   判据钉不住它（血证：同参 3517 B vs 3516 B，差 1 = 目录名 hold vs hb3 差 1）。抹成稳定占位符。
	maskGiven := ""
	if hasOutdir {
		maskGiven = outdir
	}
	row["outdir"] = gateRunStepMaskLogDir(row["outdir"], maskGiven)
	row["log"] = gateRunStepMaskLogDir(row["log"], maskGiven)
	// ★ T30（缺口 P78 · 2026-11-06）：单步档**就是**子集跑（全档 N 步只跑了这一步）⇒ 包封里
	//   落 `meta.partial=true`（判据与子集跑结尾那行**同源**：`gate_run_subset.go` 的
	//   `gateRunPartialMeta`）。消费者读 `meta.partial` 就知道这一格的绿**不代表整档绿** ——
	//   过去包封里一个「局部」字样都没有，`verdict=PASS` 极易被当成整档通过。
	gateRunPartialMeta(inv, tail)
	if rc := listCmd(inv, stdout, stderr, gateRunStepFields, []map[string]string{row}); rc != exitOK {
		return rc
	}
	return rc
}

// gateRunStepNoMaskEnv —— 关掉掩码的现成口子（非空即关；默认**开**）。探针/沙盒用，也是判据件的
// **哑化负控**：关掉它 ⇒ 可变路径漏回 stdout 可比面 ⇒ 「同参 stdout 稳定」那条断言当真红。
const gateRunStepNoMaskEnv = "ZERG_GATE_STEP_NOMASK"

// gateRunStepMaskLogDir —— 缺口 `GAP-20260927-430`（P1 · 命令面）：机器面**不印可变路径**。
//
// 病（现读）：`zerg gate run --step <步名> --json <字段>` 的包封把日志目录印进 `outdir`/`log` 两格 ——
// 那是**调用方给的** `--outdir`（目录名长短直接漏进 stdout 字节）或**命令面自建**的临时目录
// （名字带纳秒时间戳 ＋ 随机后缀）⇒ 同一 argv 换个目录名 / 换个 TMPDIR 形态，stdout 字节就变 ⇒
// 矩阵格与字节型判据钉不住它（血证：同参 3517 B vs 3516 B，差 1 = 目录名 hold vs hb3 差 1）。
// 本函数把日志目录抹成稳定占位符 `<TMP>`，让该命令的 stdout 对同参稳定。
//
// 口径：
//
//	① 调用方**显式给了** `--outdir` ⇒ 整条目录换 `<TMP>`（名字长短 / 绝对路径段一概不漏）；
//	② 其余（命令面自建）⇒ 把**本机 TMPDIR 前缀**换 `<TMP>/`（机器相关段不漏；运行期唯一后缀
//	   **保留** —— 缺口 `GAP-20260927-432/433` 要看得到「两次运行各建一处」，见在册负控 ⑦①）；
//	③ `log_body` **不抹**（那是那一步自己的逐字正文）。
//
// ★ 铁律：`os.TempDir()` / `$TMPDIR` 带不带上**尾斜杠**本身就是两态 ⇒ 匹配键先
// `TrimRight(td, "/")` 再补回一个 `/`（只写 `ReplaceAll(s, td, …)` 会只在一态红）。
func gateRunStepMaskLogDir(s, givenDir string) string {
	if s == "" || strings.TrimSpace(os.Getenv(gateRunStepNoMaskEnv)) != "" {
		return s // 现成口子：关掩码（哑化负控用）
	}
	if givenDir != "" {
		s = strings.ReplaceAll(s, givenDir, "<TMP>")
		if tr := strings.TrimRight(givenDir, "/"); tr != "" && tr != "/" {
			s = strings.ReplaceAll(s, tr, "<TMP>")
		}
	}
	if td := strings.TrimRight(os.TempDir(), "/"); td != "" {
		s = strings.ReplaceAll(s, td+"/", "<TMP>/")
		if s == td {
			s = "<TMP>"
		}
	}
	return s
}

// ── `zerg gate run --step <步名> --verify-live`：单步**只读复核**的可手敲正门 ──
//
// 病（现读实测 2026-09-27）：
//
//	· `--verify-live` 是**步骤脚本自己的**旗标（门⑪ 那件 `check-cli-contract.py` 的 §六 `R-6` 逐格回放）；
//	· `gate run` 的透传面把它交给的是**自举件** `scripts/gates/precommit-gates.sh` —— 那件不认识它
//	  ⇒ `✗ 未知参数: --verify-live`（rc=2）；
//	· 直跑 `python3 scripts/gates/check-cli-contract.py --verify-live` 是 CLI 守卫拦下的手搓形态
//	  ⇒ 这一格**只读复核没有可手敲的正门**（人只能绕 `subprocess`）。
//
// 口径（与 `gate.go` 开头那条「只转发、不翻译」同规，零新表）：
//
//	· 步名 ⇒ 命令串 的真源仍是脚本自己的 `add_step` 行（`parseAddSteps` —— 与 `gate explain`/`gate find`
//	  同一份解析），**不另抄一份步骤表**；
//	· ∵ `--verify-live` 挂在**那一步的命令串**上、不挂自举件 ⇒ 命令面把它**逐字透传给那一步的命令串**
//	  （不是透传给 `precommit-gates.sh` —— 那正是现读 rc=2 的病根）；
//	· 退码**原样转出**（这一步的命令退多少 = 命令面退多少）；命令面只在「执行前判」退 2
//	  （步名不存在/歧义、命令串不是纯 argv、缺步名）；
//	· 步名先把**逐字**匹配（与 `--json` 档同规）；逐字不中再试**唯一前缀**（手抄名字易掉「（阻断）」这类
//	  档位后缀，而 `gate ls` 的名字列是带后缀的全名）；多义 ⇒ 退 2 逐个列，不猜。
const gateLiveVerifyFlag = "--verify-live"

// gateRunStepReadonlyFlags —— `--` 之后**允许逐字透传给那一步命令串**的**只读**旗标白名单
// （★ 缺口 `GAP-20260927-276` · 逐字列举 · ✗ 不得通配）。
//
// 安全口径（默认档一个字节不改）：无 `--` 时未知旗标照旧由 `gateRunPrecheckFlags` rc=2 拒执；
// **只有显式 `--`** 才开这条透传门，且**只放只读面** —— 写面/危险档旗标（如 `--apply`/`--write`/
// `--emit`/`--fix`/`--yes`）不在表内 ⇒ 仍逐字拒执 rc=2，绝不因透传把写面/危险档命令变成可跑。
// 表内各枚均为「只看/只报/自检/只读复核」语义（值与元数据来源见各枚注释）。
var gateRunStepReadonlyFlags = []string{
	"--self-test",       // 门脚本自检（只读 · 无副作用 · 缺口判据）
	"--verify-live",     // 单步只读复核（既有正门 · 见本件 `gateRunStepLiveVerify`）
	"--list-items",      // 列条目（只读）
	"--json",            // 机器读面字段选择（只读；值是字段名，如 `counts,hits`）
	"--root",            // 只读判据树根（值是路径）
	"--zerg",            // 只读真源二进制（值是路径）
	"--no-self-test",    // 跳过自检（只读 · `check-public-face-commands.py` 面）
	"--read-only-count", // 只打印只读计数（只读 · 缺口 `GAP-20260926-147` 面）
}

// gateRunStepIsReadonly —— `a` 是不是表内那一枚只读旗标（逐字，无通配）。
func gateRunStepIsReadonly(a string) bool {
	for _, f := range gateRunStepReadonlyFlags {
		if a == f {
			return true
		}
	}
	return false
}

// gateRunStepPassthroughFlags —— 决定要逐字附到**这一步命令串**上的旗标集（缺口 `GAP-20260927-276`）：
//
//	· tail 里有 `--` ⇒ 取 `--` 之后的**全部** token；逐枚核只读白名单（旗标 token 必须命中；
//	  值 token 随前一枚命中旗标逐字带走）；不中 ⇒ 逐字判词 + 退 2（**不 exec**）。
//	· 无 `--`（= 旧 `--verify-live` 形态）⇒ 就那一枚 `--verify-live`（既有形态一字节不改）。
func gateRunStepPassthroughFlags(tail []string, stderr io.Writer) ([]string, int) {
	dash := -1
	for i, a := range tail {
		if a == "--" {
			dash = i
			break
		}
	}
	if dash < 0 {
		return []string{gateLiveVerifyFlag}, exitOK
	}
	post := append([]string(nil), tail[dash+1:]...)
	for _, a := range post {
		if !strings.HasPrefix(a, "-") || a == "-" {
			continue // 值 token：随前一枚（白名单内）旗标逐字带走
		}
		if !gateRunStepIsReadonly(a) {
			fmt.Fprintf(stderr, "✗ 非只读旗标: %s（`--` 之后只许**只读**旗标逐字透传给这一步；写面/危险档仍拒执）⇒ 退码 2\n", a)
			fmt.Fprintf(stderr, "  只读白名单（逐字 · 不得通配）: %s\n", strings.Join(gateRunStepReadonlyFlags, " "))
			return nil, exitUsage
		}
	}
	return post, exitOK
}

// gateRunWantsLiveVerify —— 这一发 tail 里有没有「走单步命令串透传」的信号旗标。
//
// ★ 缺口 `GAP-20260927-276` 起两枚都归它：① 既有的只读复核旗标 `--verify-live`；
// ② `--`（**显式**透传门 —— `--` 之后按只读白名单附到那一步的命令串上）。
// 为什么并进同一枚函数：调用点在 `gate.go` 的 `run` 支（`gate.go` 本单禁改），
// 两枚信号要触发的正是**同一条**单步命令串透传路径（`gateRunStepLiveVerify`）。
func gateRunWantsLiveVerify(tail []string) bool {
	for _, a := range tail {
		if a == gateLiveVerifyFlag || a == "--" {
			return true
		}
	}
	return false
}

// gateStepNameFrom —— tail 里 `--step` 的值（没有 ⇒ 空串）。只读、不改任何既有函数。
func gateStepNameFrom(tail []string) string {
	for i := 0; i < len(tail); i++ {
		if tail[i] == "--step" && i+1 < len(tail) {
			return tail[i+1]
		}
	}
	return ""
}

// resolveGateStep —— 步名 ⇒ 声明：**逐字**优先，不中再试**唯一前缀**（多义 ⇒ 退 2）。
// 退码：命中 ⇒ exitOK；缺名/不存在 ⇒ exitUsage（含「最像的合法输入」）；读不到声明表由调用方先判。
func resolveGateStep(decls []gateStepDecl, name string, stderr io.Writer) (gateStepDecl, int) {
	if strings.TrimSpace(name) == "" {
		fmt.Fprintf(stderr, "%s: `gate run --step <步名> %s` 要给步名（先 `zerg gate ls` 看步名）\n",
			progName, gateLiveVerifyFlag)
		return gateStepDecl{}, exitUsage
	}
	want := normStepName(name)
	hits := []gateStepDecl{}
	for _, d := range decls {
		if normStepName(d.Name) == want {
			hits = append(hits, d)
		}
	}
	if len(hits) == 0 {
		// ★ 2026-10-01（缺口 `GAP-20261001-31`）：**取消「唯一前缀档」** —— 旧形态「逐字不中再试唯一前缀」
		//   与权威面（脚本 `filter_step` **只认逐字**）口径不一：本命令面报「按 X 走」，脚本却照旧退 2
		//   （`--show-log` 那条根本跑不动）；而 `--verify-live` 那条真按前缀把**没被逐字点名**的那一步
		//   跑掉 ⇒「读音与实际不一致」。缺口 want_action 明写：_解析不中或歧义应拒执而非落到别的步_
		//   ⇒ 现在逐字（归一后）不中一律退 2 并给「最像的合法输入」，不猜、不落到别的步。
		fmt.Fprintf(stderr, "%s: 步骤名 %q **逐字**找不到（现读脚本里的 add_step 行 %d 条）⇒ 退码 2\n",
			progName, name, len(decls))
		if s := nearestSteps(decls, name, 1); len(s) > 0 {
			fmt.Fprintf(stderr, "最像的合法输入: %s\n", s[0])
		}
		for _, s := range nearestSteps(decls, name, 3) {
			fmt.Fprintf(stderr, "  候选：%s\n", s)
		}
		gateStepQuoteHint(stderr, name)
		return gateStepDecl{}, exitUsage
	}
	if len(hits) > 1 {
		fmt.Fprintf(stderr, "%s: 步骤名 %q 在脚本里出现 %d 次 ⇒ **歧义**（判据要一个答案 · 退码 2）：\n",
			progName, name, len(hits))
		for _, d := range hits {
			fmt.Fprintf(stderr, "  %s:%d  scope=%s mode=%s\n", gateScriptRel, d.Line, d.Scope, d.Mode)
		}
		return gateStepDecl{}, exitUsage
	}
	return hits[0], exitOK
}

// ── `gate run` 的**旗标组合**前移校验（缺口 `GAP-20260928-152` · 2026-10-23）─────────────
//
// 病：脚本 `main()` 里有五条**组合用法错**（同给互斥旗标 / `--step` 给了旗标而非步名），它们退的
// 是脚本自己的 `2` = **不给结论**；而命令面现把脚本的 2 归 `8`（同一条缺口的归一）⇒ 若不先判，
// 纯参数错误也会被读成「门跑了但没结论」（契约矩阵 `gate/run#--only-step 缺 --step` 两格当场红）。
//
// 治法：exec **之前**按脚本 `main()` 那五条组合臂**逐条镜像**（条件逐字照它、判词同形），命中即
// `exitUsage`（2 = 用法错）且**不跑脚本** ⇒「参数写错」全部落在 2，`8` 只留给「脚本真跑了但没给
// 结论」（前置缺件 / 自检不过 / 有步骤报 BLOCKED）。
//
// 逐条（与脚本 `main()` 同序同条件 · 值旗标的下一个 token 一律当值，与它 `need_flag_val` 同口径）：
//
//	① `--fast` 与 `--scope` 同给；② `--only-step` 缺 `--step`；③ `--only-step` 与 `--self-test` 同给；
//	④ `--step` 与 `--fast`/`--scope`/`--emit-cmd` 同给；⑤ `--step` 的值以 `-` 起头。
//
// 口径：与名面 / 值面 / 步名三条前移校验同规（只读 `tail`、不写任何件）；`--` 之后的段是**透传口**，
// 一律不判（那是给那一步命令串的旗标）。
func gateRunPrecheckFlagCombos(tail []string, stderr io.Writer) int {
	bools := map[string]bool{}
	values := map[string]string{}
	valueGiven := map[string]bool{}
	for i := 0; i < len(tail); i++ {
		a := tail[i]
		if a == "--" {
			break
		}
		if gateRunTakesValue(a) {
			valueGiven[a] = true
			if i+1 < len(tail) {
				values[a] = tail[i+1]
				i++ // 值（含以连字符开头者）逐字跳过 —— 与自举件 `need_flag_val` 同口径
			}
			continue
		}
		bools[a] = true
	}
	stepName := values["--step"]
	reject := func(detail, why string) int {
		fmt.Fprintf(stderr, "✗ %s ⇒ **用法错**（rc=%d）\n", why, exitUsage)
		fmt.Fprintf(stderr, "error.kind=usage · detail=%s · retryable=false · remedy=fix_usage\n", detail)
		fmt.Fprintf(stderr, "%s: 这一发**没跑任何步骤** —— 组合在**命令面**就校验（缺口 `GAP-20260928-152`；脚本自己只会退 2=不给结论，判不出「参数错」）\n", progName)
		return exitUsage
	}
	if bools["--fast"] && valueGiven["--scope"] {
		return reject("fast_scope_exclusive", "`--fast` 与 `--scope` 不许同用（快速档 = 默认集里按 FAST_STEPS 名单挑出的子集）")
	}
	if bools["--only-step"] && strings.TrimSpace(stepName) == "" {
		return reject("only_step_needs_step", "`--only-step` 只在单步档上有意义（要 `--step <步名> --only-step`）")
	}
	if bools["--only-step"] && bools["--self-test"] {
		return reject("only_step_selftest_exclusive", "`--only-step` 与 `--self-test` 不许同用（前者 = 真跑那一道门并跳过整套自检；后者 = 只跑那道门的自检）")
	}
	if strings.TrimSpace(stepName) != "" {
		if bools["--fast"] || valueGiven["--scope"] || valueGiven["--emit-cmd"] {
			return reject("step_single_only", "`--step` 与 `--fast` / `--scope` / `--emit-cmd` 不许同用（单步档 = 只跑那一道门）")
		}
		if strings.HasPrefix(stepName, "-") {
			return reject("step_name_is_flag", "`--step` 要一个步名（给的是旗标 "+stepName+"）")
		}
	}
	return exitOK
}

// gateRunPrecheckStepName —— 单步档**执行前**判步名（缺口 `GAP-20260928-152` · 2026-10-23）。
//
// 为什么要有它：**步名写错是命令面用法错（2）**，而脚本 `filter_step` 判到它时退的是脚本自己的
// `2` = **不给结论** ⇒ 两者同码（「参数写错」与「脚本自身不给结论」分不开）。这里在 exec
// **之前**按脚本自己的 `add_step` 声明判 —— 真源同一份（`parseAddSteps` + `normStepName`，与脚本
// `filter_step` 的「去掉反斜杠后逐字相等」同串空间），不中 / 歧义 ⇒ `exitUsage` 并给
// 「最像的合法输入」＋候选（与 `--json`/`--show-log`/`--verify-live` 三条**同一句判词**）。
//
// 缺 `--step` 或值为空 ⇒ `exitOK`（既有形态**一个字节都不动**：仍原样交给自举件，由它判）；
// 读不到脚本 ⇒ `exitOK`（脚本缺席由 `cmdGate` 更早那一步 fail-closed 退 2，这里不另立一种退码）。
func gateRunPrecheckStepName(script string, tail []string, stderr io.Writer) int {
	name := gateStepNameFrom(tail)
	if strings.TrimSpace(name) == "" {
		return exitOK
	}
	src, err := os.ReadFile(script)
	if err != nil {
		return exitOK
	}
	if _, rc := resolveGateStep(parseAddSteps(string(src)), name, stderr); rc != exitOK {
		return rc
	}
	return exitOK
}

// gateRunStepLiveVerify —— 把只读复核旗标**逐字透传给那一步的命令串**并原样转出它的退码。
// 只在 `--step <步名>` 与旗标同给时由 `gate.go` 的 `run` 支调进（**既有形态一个字节不改**：
// 缺 `--step` 的那一发仍原样走自举件，退码照旧）。
func gateRunStepLiveVerify(inv *invocation, stdout, stderr io.Writer, root, script string, tail []string) int {
	src, err := os.ReadFile(script)
	if err != nil {
		inv.setErr("blocked", "gate_script_unreadable", "门禁脚本读不到")
		fmt.Fprintf(stderr, "%s: 读不到门禁脚本 %s（%v）⇒ 不给结论（退码 8）\n", progName, gateScriptRel, err)
		return exitBlocked
	}
	d, rc := resolveGateStep(parseAddSteps(string(src)), gateStepNameFrom(tail), stderr)
	if rc != exitOK {
		inv.setErr("usage", "step_absent", "步名缺失/不存在/歧义")
		return rc
	}
	// ★ 缺口 `GAP-20260927-276`：`--` 之后按**只读白名单**取要逐字附到这条命令串上的旗标集
	//   （无 `--` ⇒ 旧形态 `--verify-live`）。不中白名单（写面/危险档）⇒ 逐字判词 + 退 2（不 exec）。
	passthrough, prc := gateRunStepPassthroughFlags(tail, stderr)
	if prc != exitOK {
		inv.setErr("usage", "step_flag_not_readonly", "`--` 之后只许只读旗标透传给这一步")
		return prc
	}
	cmdStr := strings.TrimSpace(d.Cmd)
	if cmdStr == "" {
		inv.setErr("usage", "step_cmd_absent", "这一步的命令串是空的")
		fmt.Fprintf(stderr, "%s: 这一步（%s）的命令串在脚本里是空的（%s:%d）⇒ 没东西可复核 ⇒ 退码 2\n",
			progName, d.Name, gateScriptRel, d.Line)
		return exitUsage
	}
	// 「不是纯 argv」就不猜：带 shell 语法（管道/重定向/替换/引号）的命令串**逐字**拼不出安全 argv
	// ⇒ 明说不给结论（宁退 2 也不跑一个悄悄变形的命令）。
	if strings.ContainsAny(cmdStr, "|&;<>()$`\\\"'") {
		inv.setErr("usage", "step_cmd_not_argv", "这一步的命令串含 shell 语法，逐字透传不了")
		fmt.Fprintf(stderr, "%s: 这一步（%s）的命令串不是纯 argv（含 shell 语法）：%s（%s:%d）\n",
			progName, d.Name, cmdStr, gateScriptRel, d.Line)
		fmt.Fprintf(stderr, "⇒ `%s` 没法逐字透传 ⇒ 退码 2（不猜、不翻译）\n", gateLiveVerifyFlag)
		return exitUsage
	}
	// 单实例闸（缺口 `GAP-20260927-214`）：与 `--json` 档同一把锁。
	lock, lrc := gateRunAcquireInstance(d.Name, stderr)
	if lrc != exitOK {
		inv.setErr("usage", "gate_run_concurrent", "已有在飞的门跑")
		return lrc
	}
	defer lock.release()
	argv := append(strings.Fields(cmdStr), passthrough...)
	fmt.Fprintf(stderr, "%s: 只读复核 —— 把 `%s` 逐字透传给这一步（%s）的命令串：%s\n",
		progName, strings.Join(passthrough, "` `"), d.Name, strings.Join(argv, " "))
	cmd := armChildGroup(exec.Command(argv[0], argv[1:]...))
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "ZERG_GATE_LOCK_HELD=1")
	cmd.Stdin = os.Stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	runningChild = cmd
	defer func() { runningChild = nil }()
	err = cmd.Run()
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode() // ★ 只转发、不翻译（这里是**步骤脚本自己**的码：它退 2 多半就是认不出旗标 —— 用法错，**不做 2⇒8 归一**）
	} else if err != nil {
		fmt.Fprintf(stderr, "%s: 跑不动这一步的命令串（%v）\n", progName, err)
		return exitFail
	}
	return exitOK
}

// ── `gate run` 的**旗标前移校验**（缺口 `GAP-20260928-146`）──
//
// 病（2026-09-28 现读实测）：`zerg gate run --frobnicate`
//
//	· 自举件 `scripts/gates/precommit-gates.sh` 的 arg 循环在 `main()` 的**很后面** ⇒
//	  未知参数要等「合成自检 + 软门禁」**跑完**才判到（实测：stdout 22 行先落地，
//	  然后才是 stderr 那 1 行判词）⇒ 白跑一遍；`--scope <坏值>`/`--step <不存在的步名>`
//	  同形（父代理现读：均 `rc=2`，只是**判在跑完之后**）；
//	· 后果：参数写错的代价 = 一次完整前置跑，且「参数错」与真跑在 stdout 上**不可分**。
//
// 治法（**只前移校验位、不改退码、不改既有函数行为**）：命令面在 exec 之前，按自举件
// `main()` 里那张旗标表逐枚核 `tail` —— 命中未知旗标 ⇒ **照自举件的逐字判词**（`✗ 未知参数: %s`）
// 打印后 `return exitUsage`（2，与自举件同码），**不再 exec**。
//
// 口径（为什么不另写一份步骤表 / 为什么不改退码）：
//
//	· 这一张表是自举件 `main()` 那两排 `case` 的**逐字转录**（值旗标 7 枚 —— 含命令面转正的
//	  `--since` · 布尔 6 枚 + 命令面
//	  自己的两枚），**唯一一处定义**（`gateRunValueFlags`/`gateRunBoolFlags`）；
//	· 退码**一个字节不改**：未知参数过去 2、现在 2；合法形态原样透传（exec 之前只是**看一眼**）。
//	  故「参数写错」与「跑成功」在退码上**仍然**与改前逐字相同 —— 本单治的是「**白跑**」那一半；
//	  ★ 2026-10-23（缺口 `GAP-20260928-152`）那件**待拍项已办**：脚本的 `2` 归命令面 `8` ⇒
//	  「参数写错（2）」与「不给结论（8）」已可分；**组合类**用法错（互斥旗标同给等）由
//	  `gateRunPrecheckFlagCombos` 前移到 2。
//	· 值与旗标的分野**逐字照自举件**：值旗标的**下一个 token 无论是否以连字符开头都当值**
//	  （自举件 `need_flag_val` 只数个数、不看形状）⇒ 前移校验与自举件对同一串 argv 的结论一致，
//	  不出现「命令面拒了、自举件本来会收」的新分歧。
//
// gateRunPartialTypoFlag —— `--partial`：本仓**从不存在**这枚旗标的名字，只用于定向拒执的判词
// （✗ 不是旗标登记 · ✗ 不参与 `gateRunTakesValue`/`gateRunIsBool` 的闭集判定）。
const gateRunPartialTypoFlag = "--partial"

// ★ 2026-11-05：`--since` 登进本表（**转正**）。过去它只在 `gate.go:247` 那处按 `inv.orig` 截获 ——
// 抢在 `gate.go:290` 的「旗标名前移校验」**之前** ⇒「能跑但不入册」：本表 / `gate run --help` /
// 命令树都看不见它（同一条 argv 走的是旁路，未知旗标校验根本轮不到它）。
//
// 值形态：**可选值** —— `--since [<全量趟目录>]`（给目录 ⇒ 以那次**全量趟**为基线；裸给 ⇒ 最近一次
// 全量趟，与 `--last` 同口径 · 值不以 `-` 起头，见 `gatePartialSinceArg`）。
//
// 登记**不改任何既有行为**：带 `--since` 的 argv 仍在 `gate.go:247` 就地处置（部分趟，或转全量前
// 被 `gatePartialStripSince` 摘掉）⇒ 到不了本函数，前移校验对同一串 argv 的结论逐字不变；
// 它**不是必填**（缺它 ⇒ 默认全量，一个字节不动）。
var gateRunValueFlags = []string{"--since", "--scope", "--outdir", "--candidate", "--timeout", "--emit-cmd", "--step"}

var gateRunBoolFlags = []string{"--list", "--self-test", "--only-step", "--fast", "-h", "--help",
	gateLiveVerifyFlag, // `--show-log` 在进本函数之前已被 `gateRunWantsShowLog` 截获（走单步读数档）
	// 缺口 `GAP-20261002-15`（2026-10-02）：`--cancel-on-interrupt` 是**喂给 zerg 自己** 的全局布尔
	// （main.go 的解析器 case · `wantsCancelOnInterrupt` 扫真 `os.Args`），以前没进这张表
	// ⇒ `gate run` 加它被前移校验 rc=2 拒，而 `gate.go` 那处**明明登记了子进程「供取消」**
	// ⇒ 门跑的取消路走不通。它是**命令面旗标、不透传给自举件**（与 `--show-log` 同档）。
	"--cancel-on-interrupt"}

// gateRunPrecheckFlags —— exec 之前核 `tail` 的旗标；未知 ⇒ 逐字判词 + 退 2（不 exec）。
// 只读 `tail`，不碰任何既有函数、不写任何件、不建任何目录。
func gateRunPrecheckFlags(tail []string, stderr io.Writer) int {
	for i := 0; i < len(tail); i++ {
		a := tail[i]
		// 缺口 `GAP-20260927-03`：`--` 之后的段是**透传口** —— 原样交给门脚本、
		//   不再做闭集校验（门脚本自有旗标无法经正门传 ⇒ `--` 是唯一放行口）。
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			continue // 位置参数：自举件自重排，本函数不为它下结论
		}
		if gateRunTakesValue(a) {
			i++ // 值（含以连字符开头者）逐字跳过 —— 与自举件 `need_flag_val` 同口径
			continue
		}
		if gateRunIsBool(a) {
			continue
		}
		// ★ 2026-11-05（`--since` 转正）：`--partial` 这个**名字**从来不存在（部分趟的唯一入口叫
		//   `--since`），可「部分趟」这个说法让人先猜它 —— 只给 `✗ 未知参数` 读不出「该改成什么」。
		//   这里只**换判词**：退码照旧 2、不 exec、不新增旗标；点名它不存在 + 指向 `--since`。
		if a == gateRunPartialTypoFlag || strings.HasPrefix(a, gateRunPartialTypoFlag+"=") {
			fmt.Fprintf(stderr, "✗ 未知参数: %s —— `--partial` **不存在**（本仓从未有过这枚旗标）；你要的可能是 `--since`\n", a)
			fmt.Fprintf(stderr, "%s: 部分趟的唯一入口 = `--since [<全量趟目录>]`（只跑受影响面覆盖的步骤；裸 `--since` = 最近一次全量趟）\n", progName)
			fmt.Fprintf(stderr, "error.kind=usage · detail=unknown_flag · retryable=false · remedy=fix_usage\n")
			fmt.Fprintf(stderr, "%s: 这一发**没跑任何步骤** —— `gate run` 的旗标在**命令面**就校验\n", progName)
			return exitUsage
		}
		fmt.Fprintf(stderr, "✗ 未知参数: %s\n", a)
		fmt.Fprintf(stderr, "error.kind=usage · detail=unknown_flag · retryable=false · remedy=fix_usage\n")
		fmt.Fprintf(stderr, "%s: 这一发**没跑任何步骤** —— `gate run` 的旗标在**命令面**就校验（缺口 `GAP-20260928-146`；改前先白跑合成自检＋软门禁才退 2）\n", progName)
		return exitUsage
	}
	return exitOK
}

func gateRunTakesValue(a string) bool {
	for _, f := range gateRunValueFlags {
		if a == f {
			return true
		}
	}
	return false
}

func gateRunIsBool(a string) bool {
	for _, f := range gateRunBoolFlags {
		if a == f {
			return true
		}
	}
	return false
}

// ── `gate run` 的**值面**前移校验（缺口 `GAP-20260928-153`）──────────────────────────────────
//
// 病（2026-09-28 现读实测）：`--scope <坏值>` 的**值闭集**判在**跑完之后** —— 自举件 `main()` 的
// arg 循环只认「这枚旗标要值」，值域是**后面** `build_steps()` 的 `case` 标签判的（那句
// `✗ 未知 scope:` 就是它的出口）；而 `build_steps` 在 `self_test()` 与 `precheck()` **之后**才被调到
// ⇒ 实测 stdout **175 行**先落地（合成自检），然后才退 2。旗标**名**面已由 `gateRunPrecheckFlags`
// 前移（缺口 `GAP-20260928-146`），值面未。
//
// 治法（**只前移校验位、不改退码**）：exec **之前**按自举件自己的闭集逐枚核 `--scope` 的值；
// 坏值 ⇒ 照它那句判词打印后 `return exitUsage`（2，与自举件同码），**不再 exec**。口径：
//
//	· 闭集**只在自举件里定义一处**（`build_steps()` 的 `case` 标签 + 那句 `✗ 未知 scope:` 的可用表）
//	  —— 本函数**只读**把它取出来（`gateRunScopeClosedSet`），**不复制第二份**（复制就会漂）；
//	  取不到（读不动/锚没了）⇒ **放行**：照旧交给自举件判，行为与改前逐字相同（fail-open）；
//	· 退码**一个字节不改**：坏值过去 2、现在 2；合法值原样透传（exec 之前只是**看一眼**）；
//	· 与「名面」同一种排法（`gateRunPrecheckFlags`）：只读 `tail` + 只读自举件，不写任何件、不建目录。
func gateRunPrecheckScopeValues(script string, tail []string, stderr io.Writer) int {
	scopes, list, ok := gateRunScopeClosedSet(script)
	if !ok {
		return exitOK // 闭集取不到 ⇒ 不判（放行给自举件）
	}
	for i := 0; i < len(tail); i++ {
		if tail[i] != "--scope" {
			continue
		}
		if i+1 >= len(tail) {
			return exitOK // 缺值：自举件自己的 `need_flag_val` 口径照旧（本函数不为它下结论）
		}
		v := tail[i+1]
		known := false
		for _, s := range scopes {
			if s == v {
				known = true
			}
		}
		if !known && v != "" {
			fmt.Fprintf(stderr, "✗ 未知 scope: %s（可用: %s）\n", v, list)
			fmt.Fprintf(stderr, "error.kind=usage · detail=scope_unknown · retryable=false · remedy=fix_usage\n")
			fmt.Fprintf(stderr, "%s: 这一发**没跑任何步骤**（stdout 0 行）—— `--scope` 的**值**在**命令面**就校验（缺口 `GAP-20260928-153`；改前先白跑一遍合成自检＋软门禁、stdout 175 行落地才退 2）\n", progName)
			return exitUsage
		}
		i++ // 跳过那个值（值旗标：下一枚 token 就是它的值，逐字跳过 —— 与自举件 `need_flag_val` 同口径）
	}
	return exitOK
}

// gateRunScopeClosedSet —— 从自举件**只读**取 `--scope` 的值闭集（唯一真源 = 脚本那句
// `✗ 未知 scope: %s（可用: …）` 的可用表；本函数只**解析**它，不另立一份）。返回（闭集 · 原样的
// 可用表文本 · 取到没有）。取不到 ⇒ 第三值为假 ⇒ 调用方放行（fail-open）。
func gateRunScopeClosedSet(script string) ([]string, string, bool) {
	b, err := os.ReadFile(script)
	if err != nil {
		return nil, "", false
	}
	const anchor = "✗ 未知 scope: %s（可用: "
	txt := string(b)
	i := strings.Index(txt, anchor)
	if i < 0 {
		return nil, "", false
	}
	rest := txt[i+len(anchor):]
	j := strings.Index(rest, "）")
	if j < 0 {
		return nil, "", false
	}
	list := strings.TrimSpace(rest[:j])
	parts := strings.Split(list, " / ")
	if len(parts) == 0 || parts[0] == "" {
		return nil, "", false
	}
	return parts, list, true
}

// ── `gate run` 的 **--candidate 值域**前移校验（缺口 `GAP-20260928-157`）──────────────────────
//
// 病（2026-09-28 现读实测）：`--candidate <坏值>` 的闭集判在自举件 `main()` 的 arg 循环**之后**
// （`case "${candidate_id}" in DEV-[0-9][0-9][0-9][0-9]`）⇒ 自举件走 `return 2`，脚本于是照旧往下
// 走到**尾部软门禁**那一段 ⇒ 实测 stdout **22 行**先落地（全仓术语扫描），然后才退 2。
// 名面已前移（缺口 `GAP-20260928-146`）· `--scope` 值面已前移（缺口 `GAP-20260928-153`）。
//
// 治法（**只前移校验位、不改退码、不改判词**）：exec **之前**按真源闭集核 `--candidate` 的值；
// 坏值 ⇒ 照自举件那句判词**逐字**打印后 `return exitUsage`（2，与自举件同码），**不再 exec**。口径：
//
//	· 闭集**只在真源里定义一处**（`core/internal/contract/dev-candidate.json` 的 `candidate_id_pattern`
//	  —— 自举件那句判词自己就写「照 core/internal/contract/dev-candidate.json」）⇒ 本函数复用命令面
//	  **既有**的那份解析与判定（`contract.DevCandidate()` + `candidateIDValid`，与 `zerg dev verify`
//	  同一口径），**不复制第二份**（复制就会漂）；
//	  真源取不到 ⇒ **放行**：照旧交给自举件判，行为与改前逐字相同（fail-open）；
//	· 偏序照自举件：候选闭集那一段判在 `--scope` 的 `build_steps` **之前** ⇒ 本校验挂在 `--scope`
//	  值面前移校验**之前**（两处都坏时，先出的是自举件会先出的那一条）；
//	· 退码**一个字节不改**：坏值过去 2、现在 2；合法值原样透传（exec 之前只是**看一眼**）；
//	· 与名面/`--scope` 值面同一种排法：只读 `tail` + 只读真源，不写任何件、不建目录。
func gateRunPrecheckCandidateValue(tail []string, stderr io.Writer) int {
	id := ""
	for i := 0; i < len(tail); i++ {
		if tail[i] != "--candidate" {
			continue
		}
		if i+1 >= len(tail) {
			return exitOK // 缺值：自举件自己的 `need_flag_val` 口径照旧（本函数不为它下结论）
		}
		id = tail[i+1] // 自举件同名旗标取**最后一次**出现的值 ⇒ 本函数逐字同规
		i++            // 值旗标：下一枚 token 就是它的值，逐字跳过
	}
	if id == "" {
		return exitOK // 空值：自举件 `[ -n "${candidate_id}" ]` 不触发 ⇒ 不为它下结论
	}
	spec, err := contract.DevCandidate()
	if err != nil || spec == nil {
		return exitOK // 真源取不到 ⇒ 放行给自举件（fail-open：行为与改前逐字相同）
	}
	if candidateIDValid(spec, id) {
		return exitOK
	}
	fmt.Fprintf(stderr, "✗ --candidate 的形态不对：%s（闭集 = DEV- 加四位十进制，逐字；照 core/internal/contract/dev-candidate.json）\n", id)
	fmt.Fprintf(stderr, "error.kind=usage · detail=candidate_bad · retryable=false · remedy=fix_usage\n")
	fmt.Fprintf(stderr, "%s: 这一发**没跑任何步骤**（stdout 0 行）—— `--candidate` 的**值**在**命令面**就校验（缺口 `GAP-20260928-157`；改前先白跑一遍尾部软门禁、stdout 22 行落地才退 2）\n", progName)
	return exitUsage
}

// ── `zerg gate run --step <步名> --show-log`：单步档**步内读数**的可手敲正门 ──
//
// 病（缺口 `GAP-20260928-28` · 2026-09-28 现读）：
//
//	· `gate run --step <步名> --only-step` 的透传面只回「状态计数 + 软门禁末段」——
//	  脚本的 `report()` 只对 FAIL/BLOCKED/REPORT 三档打日志尾巴，**PASS 档只打一行状态**；
//	· 那一步自己的逐格读数**只在** `<日志目录>/NN-<步名>.log`（日志目录还得先从那行
//	  `── 日志目录 …` 里抠）⇒ 「拿门跑当活值对拍器」这条正门是断的。
//
// 口径（与 `gateRunStepJSON` 同规，零新表、零新口径）：
//
//	· 步名 ⇒ 声明的真源仍是脚本自己的 `add_step` 行（`parseAddSteps` · 与 `gate explain`/`gate find` 同一份解析）；
//	· 日志件的真源仍是脚本自己落的 `results.tsv` 第 5 列 —— **不另拼路径、不自己猜**；
//	· `--show-log` 是**命令面**的旗标 ⇒ 逐字剔掉（同 `--json`），脚本收到的是它本来就认识的旗标；
//	· 退码**原样转出**（脚本退多少 = 命令面退多少）；命令面只在「执行前判」退 2。
const gateShowLogFlag = "--show-log"

// gateRunWantsShowLog —— 这一发 tail 里有没有步内读数旗标。
func gateRunWantsShowLog(tail []string) bool {
	for _, a := range tail {
		if a == gateShowLogFlag {
			return true
		}
	}
	return false
}

// gateRunStepShowLog —— 真跑那一步，再把**那一步自己的**日志正文原样打到 stdout。
// 只由 `gate.go` 的 `run` 支在 `--show-log` 且给了 `--step` 时调进（**既有形态一个字节不改**）。
func gateRunStepShowLog(inv *invocation, stdout, stderr io.Writer, root, script string, tail []string) int {
	name := gateStepNameFrom(tail)
	if strings.TrimSpace(name) == "" {
		inv.setErr("usage", "missing_step_name", "`--show-log` 只在单步档上有面")
		fmt.Fprintf(stderr, "%s: `gate run %s` 只在**单步档**（`--step <步名>`）上有面 —— 全档没有「那一步」的读数\n",
			progName, gateShowLogFlag)
		fmt.Fprintf(stderr, "例：%s gate run --step 'gofmt -l core' --only-step %s\n", progName, gateShowLogFlag)
		return exitUsage
	}
	src, err := os.ReadFile(script)
	if err != nil {
		inv.setErr("blocked", "gate_script_unreadable", "门禁脚本读不到")
		fmt.Fprintf(stderr, "%s: 读不到门禁脚本 %s（%v）⇒ 不给结论（退码 8）\n", progName, gateScriptRel, err)
		return exitBlocked
	}
	// 步名 ⇒ 声明：与 `--verify-live` 档同一份解析（逐字优先、不中再试唯一前缀、多义退 2）。
	d, rc := resolveGateStep(parseAddSteps(string(src)), name, stderr)
	if rc != exitOK {
		inv.setErr("usage", "step_absent", "步名缺失/不存在/歧义")
		return rc
	}
	// `--show-log`（命令面旗标）逐字剔掉：透传给被包的脚本会被它当未知参数拒掉（rc=2）。
	scriptTail := make([]string, 0, len(tail))
	for _, a := range tail {
		if a == gateShowLogFlag {
			continue
		}
		// 缺口 `GAP-20261002-15`：同全量档 —— 命令面旗标不透传给自举件（它只认自己那张表）。
		if a == "--cancel-on-interrupt" || a == "--cancel-on-interrupt=true" {
			continue
		}
		scriptTail = append(scriptTail, a)
	}
	// 日志目录：`--outdir` 给了就用它，没给就自建一个 —— 因为要按它**读回** results.tsv（与 `--json` 档同规）。
	outdir := ""
	for i := 0; i < len(scriptTail); i++ {
		if scriptTail[i] == "--outdir" && i+1 < len(scriptTail) {
			outdir = scriptTail[i+1]
		}
	}
	if strings.TrimSpace(outdir) == "" {
		prefix := "zerg-gate-step-" + time.Now().Format("20060102-150405.000000000") + "-"
		base, mkErr := os.MkdirTemp(os.TempDir(), prefix+"*")
		if mkErr != nil {
			inv.setErr("failed", "outdir_unwritable", mkErr.Error())
			fmt.Fprintf(stderr, "%s: 建不了日志目录（%s*）：%v ⇒ 不给结论（退码 8）\n",
				progName, filepath.Join(os.TempDir(), prefix), mkErr)
			return exitBlocked
		}
		defer os.RemoveAll(base) // ★ 自回收（缺口 `GAP-20261001-58`：本目录是命令面**自建**的临时日志目录、只用于本轮读回 results.tsv ⇒ 没用 `--outdir` 时函数返回即清；给了 `--outdir` 的调用方不受影响）
		outdir = base
		scriptTail = append(scriptTail, "--outdir", outdir)
	}
	// 单实例闸（缺口 `GAP-20260927-214`）：与 `--json`/`--verify-live` 档同一把锁。
	lock, lrc := gateRunAcquireInstance(d.Name, stderr)
	if lrc != exitOK {
		inv.setErr("usage", "gate_run_concurrent", "已有在飞的门跑")
		return lrc
	}
	defer lock.release()
	// 真跑那一步（执行面 = 脚本自己；命令面只转出退码 · 人面报告转 stderr，stdout 只留读数）。
	cmd := armChildGroup(exec.Command("bash", append([]string{script}, scriptTail...)...))
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "ZERG_GATE_LOCK_HELD=1")
	cmd.Stdin = os.Stdin
	var human bytes.Buffer
	cmd.Stdout = &human
	cmd.Stderr = stderr
	runningChild = cmd
	err = cmd.Run()
	runningChild = nil
	rc = exitOK
	if ee, ok := err.(*exec.ExitError); ok {
		rc = ee.ExitCode() // ★ 只转发、不翻译：脚本退多少就返多少
	} else if err != nil {
		fmt.Fprintf(stderr, "%s: 跑不动门禁脚本：%v\n", progName, err)
		return exitFail
	}
	_, _ = io.Copy(stderr, &human)
	// 读数真源 = 脚本自己落的结果表第 5 列（这一步的日志件绝对路径）；命令面只**原样读回**。
	logPath := ""
	if body, rerr := os.ReadFile(filepath.Join(outdir, "results.tsv")); rerr == nil {
		for _, ln := range strings.Split(strings.TrimRight(string(body), "\n"), "\n") {
			fields := strings.Split(ln, "\t")
			if len(fields) < 5 {
				continue
			}
			logPath = strings.TrimSpace(fields[4])
			break
		}
	} else {
		fmt.Fprintf(stderr, "%s: 结果表读不到（%s）：%v ⇒ 这一格的读数**不给结论**（不许当绿）\n",
			progName, filepath.Join(outdir, "results.tsv"), rerr)
	}
	if logPath == "" {
		fmt.Fprintf(stderr, "%s: 结果表里读不到日志件路径 ⇒ 无正文可回（不许编格数）\n", progName)
		_, _ = io.WriteString(stdout, "（读不到：脚本没落结果表 / 结果表无可读行）\n")
		return rc
	}
	body, lerr := os.ReadFile(logPath)
	if lerr != nil {
		fmt.Fprintf(stderr, "%s: 步骤日志件读不到（%s）：%v ⇒ 写「（读不到）」（不许编格数）\n", progName, logPath, lerr)
		_, _ = io.WriteString(stdout, "（读不到：日志件不可读）\n")
		return rc
	}
	fmt.Fprintf(stderr, "%s: 步内读数 —— %s（%s:%d）· 日志件 %s\n", progName, d.Name, gateScriptRel, d.Line, logPath)
	_, _ = stdout.Write(body)
	return rc
}

// ── 门跑**单实例闸**（缺口 `GAP-20260927-214` · P0）────────────────────────────────────────────
//
// 病（现读亲核 · 2026-09-27）：门脚本全书（`scripts/gates/`）零单实例锁 —— `flock` 命中全在
// `core/internal/`（命令面自己这一侧），门脚本没有闸 ⇒ 多个上层同时起门即**叠加成多份**
// （那次 CPU 雪崩：进程 1175 · load 203）。本件是门脚本的**调起点之一**（缺口正文列的第 5 个
// 调起点），故闸落在**命令面这一侧**：exec 之前拿一把**跨进程 flock**，拿到才跑。
//
// 口径（为什么是这里、为什么不改退码语义）：
//
//	· 锁真源 = **内核 flock（`LOCK_EX|LOCK_NB`）**，不是「锁文件在不在」这种脆判据 ——
//	  持锁进程**被杀/退出，内核自动放锁**（不会留死锁），所以「锁文件常驻不删」是**故意的**
//	  （删锁文件会与并发持有者竞态，同 `core/internal/loopcore/lease.go` 那条口径）；
//	· 拿不到锁 = **不给结论**：照缺口要的「打印『已有在飞的门跑』+ 持锁者信息」后退 **2**
//	  （`exitUsage`）—— **不排队、不静默叠加**（排队正是雪崩的机制）；
//	· **fail-open**：锁目录/锁文件造不出来（无写权限等）⇒ 只出一行警告、**照跑**，
//	  退码与改前**逐字相同**（「单个跑不受影响」这一条不许被基建问题破坏）；
//	· 现成口子 = 环境变量 `ZERG_GATE_NO_LOCK=1`（本单**不加 CLI 旗标**：旗标登记与用法串
//	  在 `main.go`，归父代理统一落 —— 见回执「CLI 缺口」栏）；
//	· 锁目录 = `$ZERG_GATE_LOCK_DIR`（探针/沙盒用）→ 否则 `<TMPDIR>/zerg-gate-instance/`
//	  —— **不往仓里写任何件**（工作树零污染）。
const gateInstanceLockFile = "gate-run.lock"

const gateLockDirEnv = "ZERG_GATE_LOCK_DIR"

// gateNoLockEnv —— 关闸的现成口子（非空即关；默认**开**）。
const gateNoLockEnv = "ZERG_GATE_NO_LOCK"

// gateInstanceLock —— 一次拿住的单实例闸（`f == nil` = 没拿/关闸/fail-open，release 是空操作）。
type gateInstanceLock struct {
	f  *os.File
	hb *gateLockHeartbeat // 心跳泵（nil = 关 / fail-open）；release 先停它再放锁
}

// release —— 放锁 + 关 fd（内核据此让下一个进程拿到）。nil 安全。
func (l *gateInstanceLock) release() {
	if l == nil || l.f == nil {
		return
	}
	l.hb.stop() // 先停心跳，再放锁：不许放锁之后还去写下一发已经接管的锁件
	_ = syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
	_ = l.f.Close()
	l.f = nil
}

// gateInstanceLockPath —— 锁文件路径（仓外：`$ZERG_GATE_LOCK_DIR` 或 `<TMPDIR>/zerg-gate-instance/`）。
func gateInstanceLockPath() string {
	if d := strings.TrimSpace(os.Getenv(gateLockDirEnv)); d != "" {
		return filepath.Join(d, gateInstanceLockFile)
	}
	return filepath.Join(os.TempDir(), "zerg-gate-instance", gateInstanceLockFile)
}

// gateRunAcquireInstance —— exec 之前拿单实例闸。退码：拿到 ⇒ `exitOK`（`release()` 放锁）；
// 别人持有 ⇒ `exitUsage`（2 · 「不给结论」）且已在 stderr 点名持锁者；基建问题 ⇒ `exitOK`（fail-open）。
func gateRunAcquireInstance(step string, stderr io.Writer) (*gateInstanceLock, int) {
	if strings.TrimSpace(os.Getenv(gateNoLockEnv)) != "" {
		return nil, exitOK // 现成口子：关闸（默认开）
	}
	p := gateInstanceLockPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		fmt.Fprintf(stderr, "%s: ⚠ 单实例闸：建不了锁目录（%s）：%v ⇒ 放行（退码不变）\n",
			progName, filepath.Dir(p), err)
		return nil, exitOK
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		fmt.Fprintf(stderr, "%s: ⚠ 单实例闸：开不了锁文件（%s）：%v ⇒ 放行（退码不变）\n", progName, p, err)
		return nil, exitOK
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		fmt.Fprintf(stderr, "✗ 已有在飞的门跑（单实例闸 · 缺口 `GAP-20260927-214`）⇒ **拒绝并发 · 不给结论 · rc=2**\n")
		fmt.Fprintf(stderr, "%s: 持锁者（真源 = %s，由持锁进程落笔）：\n", progName, p)
		if body, rerr := os.ReadFile(p); rerr == nil && strings.TrimSpace(string(body)) != "" {
			for _, ln := range strings.Split(strings.TrimRight(string(body), "\n"), "\n") {
				fmt.Fprintf(stderr, "  %s\n", ln)
			}
		} else {
			fmt.Fprintf(stderr, "  （锁文件读不到持锁者信息：%v —— 但锁确实被别的进程持有）\n", rerr)
		}
		// ★ T-04：心跳超 `ZERG_LOCK_STALE_S` ⇒ 判死（只报不抢 · rc 仍是 2）。
		gateLockDiagnoseHolder(p, stderr)
		fmt.Fprintf(stderr, "%s: 本发**一步都没跑**（不排队、不叠加）；等那一趟完了再发（清场：`ZERG_GATE_NO_LOCK=1` 可显式关闸）\n", progName)
		_ = f.Close() // 关本地 fd（没拿到锁，无锁可放；持有者的锁不受影响）
		return nil, exitUsage
	}
	// 拿到 ⇒ 把**自己**的持锁者信息落到锁文件（下一发读它来点名），
	// 并按 `ZERG_LOCK_HEARTBEAT_S` 起心跳泵（T-04：心跳停 ⇒ 等锁方快速判死）。
	hb := gateLockAnnounce(f, step, stderr)
	return &gateInstanceLock{f: f, hb: hb}, exitOK
}

// ── 缺口 `GAP-20260927-286`：`gate run --json` 面补 `per_rule` 与 `examples`（P2 · 命令面）────────────
//
// 病（现读实测 · 2026-09-27）：`zerg gate run --step <步名> --json <字段>` 只出九格；而门步
// （`check-doc-name`/`check-doc-meta` 一族）的**逐规则命中数**与**样例命中**只落在**那一步自己的
// 日志正文**里（`log_body` 的真源 = 结果表第 5 列那件日志）⇒ 消费者要拿到「哪条规则命中几条、
// 典型例子是什么」只能翻文本。本补两格**从那段日志正文解析出来**：
//
//	per_rule —— `{"N2":8,"N3":43,…}`（规则号 ⇒ 命中数）
//	examples —— `{"N2":["…","…"],…}`（规则号 ⇒ 样例行，前缀 `· ` 已剥）
//
// 口径（与 `verdict`/`log_body` 同一条纪律）：
//
//	· 真源仍是**脚本自己落的日志正文** ⇒ 命令面不自己跑任何东西（✗ 不另起子进程、✗ 不自己判 PASS/FAIL）；
//	· 日志里没有这一形态（别的门没有逐规则段 / 日志读不到 / 结果表没落）⇒ 两格写「（读不到…）」哨兵，**不许编数**；
//	· 行形逐字取自 `check-doc-name` 的 `cdnPrint` 与 `check-doc-meta` 的 `cdmPrintLines`（同一方言）：
//	     `  N2 [FAIL] ②空格/全角：… —— 命中 8（可改面 8 · 冻结区 0）`
//	     `      · 设计-判据 CLI 化-v1.0-20260930.md → 名称含 U+0020`
//	· 哑化负控：`ZERG_GATE_STEP_NOPERRULE` 非空 ⇒ 跳过解析（判据件据此证「解析出来的值」那条断言能判红）。

// gateRunStepNoPerRuleEnv —— 关掉 `per_rule`/`examples` 解析的现成口子（非空即关；默认**开**）。哑化负控用。
const gateRunStepNoPerRuleEnv = "ZERG_GATE_STEP_NOPERRULE"

// gateRunStepPerRuleMiss —— 日志里没有逐规则/样例段时两格共用的哨兵（不许编数）。
const gateRunStepPerRuleMiss = "（读不到：这一步的日志里没有逐规则/样例段）"

// gateRunStepPerRuleRe —— 「逐规则命中」那一行的形态：`  <规则号> [<档>] <说明> —— 命中 <N>（…）`。
//
//	规则号 = 字母＋数字（`N1..N7` / `M1…`）；命中数取 `—— 命中 <N>（` 里的 N。
var gateRunStepPerRuleRe = regexp.MustCompile(`^  ([A-Za-z]+[0-9]+) \[[^\]]*\] .*—— 命中 ([0-9]+)（`)

// gateRunStepPerRule —— 从门步日志正文里抠「逐规则命中数」+「样例行」（缺口 `GAP-20260927-286`）。
// 返回两条 **JSON 字符串**（信封的值格是字符串 ⇒ 逐字 JSON 串，消费者可再解一层）；没有这一形态 ⇒ 哨兵。
func gateRunStepPerRule(logBody string) (string, string) {
	if strings.TrimSpace(logBody) == "" ||
		strings.HasPrefix(strings.TrimSpace(logBody), "（读不到") ||
		strings.TrimSpace(os.Getenv(gateRunStepNoPerRuleEnv)) != "" {
		return gateRunStepPerRuleMiss, gateRunStepPerRuleMiss
	}
	perRule := map[string]int{}
	examples := map[string][]string{}
	cur := ""
	for _, ln := range strings.Split(logBody, "\n") {
		if m := gateRunStepPerRuleRe.FindStringSubmatch(ln); m != nil {
			if n, err := strconv.Atoi(m[2]); err == nil {
				perRule[m[1]] = n
			}
			cur = m[1]
			continue
		}
		body := strings.TrimSpace(ln)
		if cur == "" || !strings.HasPrefix(body, "· ") {
			continue
		}
		ex := strings.TrimPrefix(body, "· ")
		if strings.HasPrefix(ex, "…另 ") {
			continue // 截断标记（`…另 N 条（--max-examples 调整）`）不是一条样例
		}
		examples[cur] = append(examples[cur], ex)
	}
	if len(perRule) == 0 {
		return gateRunStepPerRuleMiss, gateRunStepPerRuleMiss
	}
	pb, _ := json.Marshal(perRule)
	eb, _ := json.Marshal(examples)
	return string(pb), string(eb)
}

// ── 缺口 `GAP-20261001-35`：单步档**不带 `--only-step`** 时 stdout 首行显式声明 ──────────────────────
//
// 病（现读实测 · 2026-10-01 · laneB431 专核）：`zerg gate run --step <步名>` **不给** `--only-step`
// 时，脚本先跑整套『合成步骤·不碰真目标』自检（`precommit-gates.sh` 的 `self_test()`），其输出与
// 真那一步的输出**混在同一条 stdout** 上（自检在 :1 与 :91 印出 glossary 等脚本名，真那一步在 :200）
// ⇒ 已有**两次独立证人**把它当成「跑成了别门」并据此报缺口（`GAP-20261001-31` 因此误入账后又销为不做）。
//
// 治法（只补命令面能补的那一半）：命令面在 exec **之前**往 stdout 补一行**显式声明**（= stdout 首行 ·
// 逐字串见 `gateRunStepMixedNotice`）—— 它同时就是**自检段的可机检分隔标记**（按该串定位即知
// 「以下全是自检、不是你要跑的那一步」）；真跑段的分隔标记是脚本自己那行 `── 单步档（--step）：… ──`。
//
// 排除面（声明会失真的都排除）：
//
//	· `--only-step`（跳过整套合成自检）/ `--self-test`（只跑该门**自己**的自检）—— 两者都不产合成段；
//	· `--json` / `--show-log` / `--verify-live` / `--` 四档由 `gate.go` 的 run 支**更早返回**
//	  （它们各自的 stdout 面是包封 / 只有那一步的日志正文 / 那一步命令串的 stdout —— 不混合成段）
//	  ⇒ 根本走不到本函数；
//	· 全档（缺 `--step`）⇒ 没有「你要跑的那一步」，本函数不触发。
//
// 哑化负控：`ZERG_GATE_STEP_NONOTICE` 非空 ⇒ 不打这行（判据件据此证「首行必须出现」那条断言能判红）。

// gateRunStepMixedNotice —— stdout 首行那串**逐字声明**（缺口账 `GAP-20261001-35` 的 want 原文）。
const gateRunStepMixedNotice = "以下为合成自检输出，不是你要跑的那一步"

// gateRunStepNoNoticeEnv —— 关掉该声明的现成口子（非空即关；默认**开**）。哑化负控用。
const gateRunStepNoNoticeEnv = "ZERG_GATE_STEP_NONOTICE"

// gateRunWantsMixedNotice —— 这一发是不是「单步档 · 不带 `--only-step`」那种会先跑整套合成自检的形态。
func gateRunWantsMixedNotice(tail []string) bool {
	if strings.TrimSpace(os.Getenv(gateRunStepNoNoticeEnv)) != "" {
		return false // 现成口子：关声明（哑化负控用）
	}
	if strings.TrimSpace(gateStepNameFrom(tail)) == "" {
		return false // 非单步档：没有「你要跑的那一步」这一说法
	}
	for _, a := range tail {
		if a == "--only-step" || a == "--self-test" {
			return false // 这两档不产合成自检段 ⇒ 声明会失真
		}
	}
	return true
}

// gateRunStepNotice —— 把那行显式声明写进 stdout（由 `gate.go` 的 run 支在 exec **之前**调 ⇒ 它是 stdout 首行）。
func gateRunStepNotice(stdout io.Writer) {
	fmt.Fprintf(stdout, "%s（不带 `--only-step` 时先跑整套『合成步骤·不碰真目标』自检；你要跑的那一步在自检段之后）\n",
		gateRunStepMixedNotice)
}
