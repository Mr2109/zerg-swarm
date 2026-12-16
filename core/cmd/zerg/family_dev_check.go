// family_dev_check.go —— `zerg dev check --syntax`：**类型面只读正门**（GAP-20260927-377 · P0）。
//
// 病灶（缺口逐字）：gofmt 绿 ≠ 能编译 —— `routeWriteGate` 返回 `(int, bool)`，单值 `return rc`
// 的补丁 `gofmt -e/-l` 全绿却**过不了编译**；而施工卵的禁跑清单里含 `go build|vet` ⇒ 类型面
// **没有任何编译器背书**（本批施工卵自报：用 DEV-0240 修成 `return rc, false`，全靠自己读代码发现）。
//
// 本命令的落法：给施工类派单一条**只判定、不产物**的正门 —— 真跑一次编译 / 类型检查，
// 制品一律丢到 `os.DevNull`（`-o /dev/null`：不落任何制品、不碰 `bin/`、不改工作树），
// 把编译器 / `go vet` 的判决**原样转出**（rc + stderr 首行）。
//
// 形态（逐字）：
//
//	zerg dev check --syntax [--file <仓内相对 .go 件>]… | [--pkg <包>]… [--vet] [--json <字段>]
//	zerg dev check --test --pkg <core/…|agent/…>[,<…>] [--run <正则>] [--timeout <时长>]
//
// `--test` 档（2026-11-05 · D2「快验口」）：按「包 + 正则」只跑相关那几个测 —— 改一件不必等
// 整套门。口径见本件 `cmdDevCheckTest` 的三条：白名单（core/agent 具体子包）· 原样透传
// （不摘要不截尾）· **不算门**（门仍只认 `gate run`）。
//
// 目标缺 ⇒ 2（不给结论 · 空转不许放绿）；仓根 / `core/` 模块解析不到 ⇒ 8（不猜）；
// `--vet` ⇒ 跑 `go vet`（含类型面），默认 ⇒ 跑 `go build -o /dev/null`（要**真编**那一条）。
//
// rc：0 类型面过 · 2 编译 / 类型不过 · 8 前置缺（读不到 ⇒ 不给结论）。
//
// ★ GAP-20261029-14：`--syntax` 档的目标两种形态都收 —— `--pkg core/cmd/zerg`（仓根相对 ·
// 模块随首段选）与 `--pkg ./cmd/zerg`（core 模块相对 · 旧形态）；`--file` 按件所在目录选模块
// （`core/…` 与 `agent/…` 都编）。归一在入口一次做完 ⇒ 不再有「包路写对了却 stat 不到」的假红。
// 仍是只读：go 制品丢 /dev/null、零仓内件、不进危险档（安全等级不变）。
// 本命令**只读**（零写盘、零副作用 · 不进危险档清单）。
//
// ★ 边界（照实说）：本件由 lane R3 落；**命令树登记在 main.go（R1 独占）** ⇒ 登记前本命令
// **不可达**（行为面待重编）。同批随动（门78 新命令随动总账 · 阻断）见随件说明：
// `devFamilyClosure`（dev_proposal_test.go）· `cli-matrix.json` must-fail（R2/R4/R5）·
// `cli-contract-baseline.json` 计数 · `公开标记.tsv` + 两器排除 · 门69 `check-help-shape` BASELINE ·
// 公开面命令 counts。**不落齐这些面 ⇒ 门78 判红**（不得单独落 main.go 那一处）。
package main

import (
	"context"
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
)

// devCheckFields —— `--json` 面上可取的全部字段（K1：机器面先定）。
var devCheckFields = []string{"pkg", "mode", "rc", "ok", "say"}

// devCheckTimeout —— 单包编译 / vet 的墙钟上限（秒）。超时 ⇒ 当「不给结论」那一档（8）。
const devCheckTimeout = 300 * time.Second

// cmdDevCheck —— `zerg dev check --syntax`：类型面只读正门（零制品 · 编译判决原样转出）。
func cmdDevCheck(inv *invocation, stdout, stderr io.Writer) int {
	// ① 用法规矩：多余位置参数 ⇒ 2（在任何盘面动作之前判 · 同族体例）。
	if len(inv.args) > 0 {
		inv.setErr("usage", "extra_args", "多余位置参数")
		fmt.Fprintf(stderr, "%s: dev check 不收位置参数（多给了 %q）—— 目标一律走 `--file` / `--pkg`\n", progName, inv.args[0])
		return exitUsage
	}
	// ② 两档互斥：`--syntax` = 类型面只读那一档（编一次）；`--test` = 按「包 + 正则」跑 go test
	//    的快验档。都不给 / 同时给 ⇒ 2（不替人猜要跑哪一档）。
	syntaxGiven, testGiven := inv.hasFlag("--syntax"), inv.hasFlag("--test")
	if syntaxGiven && testGiven {
		inv.setErr("usage", "syntax_and_test_conflict", "`--syntax` 与 `--test` 互斥")
		fmt.Fprintf(stderr, "%s: `--syntax`（类型面只读 · 编一次）与 `--test`（跑测）是**两档**，不许同给 ⇒ 退码 2\n", progName)
		return exitUsage
	}
	if testGiven {
		return cmdDevCheckTest(inv, stdout, stderr)
	}
	if !syntaxGiven {
		inv.setErr("usage", "missing_syntax_flag", "缺 --syntax / --test")
		fmt.Fprintf(stderr, "%s: `dev check` 要给 `--syntax`（类型面只读正门）或 `--test`（按包跑测）—— 形态：\n", progName)
		fmt.Fprintf(stderr, "  %s dev check --syntax [--file <仓内相对 .go 件>]… | [--pkg <包>]… [--vet]\n", progName)
		fmt.Fprintf(stderr, "  %s dev check --test --pkg <core/…|agent/…>[,<…>] [--run <正则>] [--timeout <时长>]\n", progName)
		return exitUsage
	}
	// ③ `--run` 只属 `--test` 档 —— 在 `--syntax` 档给了就是误用（静默忽略 = 假绿）。
	//    （`--timeout` 不在此列：它是**全局**墙钟旗标，`--syntax` 编大包时给它是正当用法。）
	if inv.hasFlag("--run") {
		inv.setErr("usage", "test_only_flag", "`--run` 只属 `--test` 档")
		fmt.Fprintf(stderr, "%s: `--run` 只在 `dev check --test` 那一档有效（`--syntax` 档给了就是误用）⇒ 退码 2\n", progName)
		return exitUsage
	}
	files := trimAll(inv.flagVals("--file"))
	pkgs := trimAll(inv.flagVals("--pkg"))
	if len(files) == 0 && len(pkgs) == 0 {
		inv.setErr("usage", "missing_target", "缺目标（--file / --pkg）")
		fmt.Fprintf(stderr, "%s: `dev check --syntax` 至少要一个 `--file <件>` 或 `--pkg <包>` —— 空目标 ⇒ **不给结论**（不静默放绿）\n", progName)
		return exitUsage
	}
	// ③ 件名形状（同 `dev edit` 的作用域口径：仓内相对路径 · 不许绝对 / `..`）。
	if why := declaredFilesWhy(files); why != "" {
		inv.setErr("usage", "bad_file_path", why)
		fmt.Fprintf(stderr, "%s: %s\n", progName, why)
		return exitUsage
	}
	// ④ 仓根（读不到 ⇒ 8 · 不猜）。模块根（core / agent）见 ⑥ —— 目标定下哪些模块再逐个现读。
	root := repoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 不给结论（退码 8）\n", progName)
		fmt.Fprintf(stderr, "下一步：cd <仓根> 再跑，或 export ZERG_REPO=<仓根>\n")
		return exitBlocked
	}
	// ⑤ 目标 → (模块根, go 包实参)。GAP-20261029-14 收掉的两种**假红**形态：
	//      `--pkg core/cmd/zerg`   照旧按 core 模块相对拼 ⇒ `core/core/cmd/zerg` ⇒ 只 stat 不到
	//                              ⇒ 包路写对了却判「类型面不过」（与真编不过不可分辨）
	//      `--file agent/…/x.go`   只认 core 模块 ⇒ 半仓的件连编都编不了
	//    ⇒ 包先归一成 (模块, 包实参)：首段是 `core` / `agent` 的按**仓根相对**选模块，
	//    否则按 core 模块相对（旧形态 `./cmd/zerg` / `cmd/zerg` 逐字不变）；件按所在目录选模块。
	//    拒执全在白名单里做完 ⇒ 越界目标零子进程、零输出、退码 2。
	var targets []devCheckTarget
	seen := map[string]bool{}
	addTarget := func(tr devCheckTargetTry) bool {
		if tr.bad != devCheckBadNone {
			devCheckSetTargetErr(inv, stderr, tr.bad, tr.why)
			fmt.Fprintf(stderr, "%s: %s\n", progName, tr.why)
			fmt.Fprintf(stderr, "  目标只收 `core/…` 与 `agent/…` 两个模块里的**具体 Go 包**（例：--pkg core/cmd/zerg · --file agent/internal/backend/manager.go）⇒ 退码 2\n")
			return false
		}
		key := tr.modDir + "\x00" + tr.pkgArg
		if seen[key] {
			return true
		}
		seen[key] = true
		label := tr.modDir
		if rel := strings.TrimPrefix(tr.pkgArg, "./"); rel != "." {
			label = tr.modDir + "/" + rel
		}
		targets = append(targets, devCheckTarget{modDir: tr.modDir, pkgArg: tr.pkgArg, label: label})
		return true
	}
	for _, f := range files {
		if !addTarget(devCheckSyntaxFileTarget(f)) {
			return exitUsage
		}
	}
	for _, p := range pkgs {
		if !addTarget(devCheckSyntaxPkgTarget(p)) {
			return exitUsage
		}
	}
	// ⑥ 模块根：目标用到的模块逐个现读 `go.mod`（读不到 ⇒ 8 · 不猜）。
	modAbs := map[string]string{}
	for _, t := range targets {
		if _, ok := modAbs[t.modDir]; ok {
			continue
		}
		abs := filepath.Join(root, t.modDir)
		if st, err := os.Stat(filepath.Join(abs, "go.mod")); err != nil || st.IsDir() {
			inv.setErr("blocked", "core_module_absent", "模块根的 go.mod 不在")
			fmt.Fprintf(stderr, "%s: `%s/go.mod` 不在盘上（%s）⇒ 不给结论（退码 8 · 不猜模块根）\n", progName, t.modDir, abs)
			fmt.Fprintf(stderr, "下一步：zerg repo status（确认仓根与 core/go.mod 在盘）\n")
			return exitBlocked
		}
		modAbs[t.modDir] = abs
	}
	// ⑦ 编译 / vet 模式（默认 go build -o /dev/null —— 要「真编」那一条）。
	mode, argv0 := "build", []string{"build", "-mod=mod", "-o", os.DevNull}
	if inv.hasFlag("--vet") {
		mode, argv0 = "vet", []string{"vet", "-mod=mod"}
	}

	rows := []map[string]string{}
	failed := 0
	for _, t := range targets {
		rc, say := devCheckRun(modAbs[t.modDir], argv0, t.pkgArg)
		ok := rc == 0
		if !ok {
			failed++
		}
		rows = append(rows, map[string]string{
			"pkg": t.label, "mode": mode,
			"rc": fmt.Sprintf("%d", rc), "ok": fmt.Sprintf("%t", ok), "say": say,
		})
	}
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, rows)
	}
	for _, r := range rows {
		mark := "过"
		if r["rc"] != "0" {
			mark = "不过"
		}
		fmt.Fprintf(stdout, "  %-6s %-28s rc=%s → %s\n", r["mode"], r["pkg"], r["rc"], mark)
		if r["say"] != "" {
			fmt.Fprintf(stdout, "         ↳ %s\n", r["say"])
		}
	}
	if failed > 0 {
		inv.setErr("usage", "type_face_failed", fmt.Sprintf("%d/%d 个包类型面不过", failed, len(targets)))
		fmt.Fprintf(stderr, "%s: 类型面**不过** —— %d/%d 个包没过（编译 / vet 判决见上 · 原样转出，不润色）⇒ 退码 2\n", progName, failed, len(targets))
		return exitUsage
	}
	fmt.Fprintf(stderr, "%s: 类型面**过** —— %d 个包（mode=%s · 制品丢 /dev/null · 零制品 · GAP-20260927-377 · GAP-20261029-14）\n", progName, len(targets), mode)
	return exitOK
}

// devCheckRun 在 core 模块目录里跑一次 `go <argv0…> <pkg>`，返回 (rc, stderr 首行)。
// 超时 / 起不来 ⇒ rc=8（**不给结论** · 不冒充「不过」也不冒充「过」）；否则 rc = go 自己的退码。
func devCheckRun(coreDir string, argv0 []string, pkg string) (int, string) {
	ctx, cancel := context.WithTimeout(context.Background(), devCheckTimeout)
	defer cancel()
	args := append(append([]string{}, argv0...), pkg)
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = coreDir
	// 与 `work run` 同一口径：TMPDIR 指到不可用目录时回落系统临时根（否则 go 在 `creating work dir` 就死，
	// 被误读成「语法/类型不过」——环境坏不许冒充代码判决）。
	env, _ := devRunEnv()
	cmd.Env = append(env, "GOFLAGS=-mod=mod")
	var eb strings.Builder
	cmd.Stderr = &eb
	err := cmd.Run()
	say := firstNonEmptyLine(eb.String())
	if ctx.Err() == context.DeadlineExceeded {
		return exitBlocked, fmt.Sprintf("超时（%s）—— 不给结论；下一步：zerg dev check --test --pkg <包> --run <正则>（收窄后重跑）", devCheckTimeout)
	}
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode(), say
		}
		// 起不来 go（PATH 里没有）⇒ 不给结论（8），不冒充判决。
		return exitBlocked, "起不了 `go`：" + err.Error() + " —— 不给结论；下一步：go version（先确认本机 Go 可用）"
	}
	return 0, say
}

// firstNonEmptyLine 取一段文本里第一行非空（错误文案要给下一步且不许灌满屏 · stderr 可能很长）。
func firstNonEmptyLine(s string) string {
	for _, ln := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(ln); t != "" {
			return t
		}
	}
	return ""
}

// ---- `--syntax` 档的目标归一（GAP-20261029-14）------------------------------------------
//
// 为什么要归一：`go build` / `go vet` 的包实参**相对模块根**，而派单、缺口账、`--file` 一律写
// **仓根相对**路径 ⇒ 两种口径必须在入口一次对齐。否则失败的不是判决、是路径：
// `--pkg core/cmd/zerg` 照旧拼成 core 模块相对的 `./core/cmd/zerg`，go 只会 stat 不到，
// 于是「包路写对了却判类型面不过」（假红 · 与「真编不过」不可分辨 —— 这种绿/红都没有信息量）。

// devCheckTarget —— `--syntax` 档的一个编译目标。
type devCheckTarget struct {
	modDir string // 模块根（仓根相对：core / agent）
	pkgArg string // 交给 go 的包实参（相对该模块根：`./x` / `.`）
	label  string // 人面 / 机器面的标签（仓根相对：`core/x`）
}

// 目标不合格的类别。★ detail 的登记面只认 `setErr(kind, <字面量>, msg)` 的第二参**字面量**：
// 经一个变量转手就扫不到（门⑤ 会把「已登记值现读消失」判红）⇒ 类别在这里定，字面量留在调用点。
const (
	devCheckBadNone = iota
	devCheckBadFileEmpty
	devCheckBadFileNotGo
	devCheckBadFileOutside
	devCheckBadPkgEmpty
	devCheckBadPkg
)

// devCheckTargetTry —— 归一结果：bad≠None ⇒ 拒执（why 给人话，modDir / pkgArg 无意义）。
type devCheckTargetTry struct {
	modDir string
	pkgArg string
	why    string
	bad    int
}

// devCheckSetTargetErr —— 类别 ⇒ setErr（第二参**逐案给字面量**，登记面才扫得到）。
func devCheckSetTargetErr(inv *invocation, stderr io.Writer, bad int, why string) {
	switch bad {
	case devCheckBadFileEmpty:
		inv.setErr("usage", "bad_file_path", why)
	case devCheckBadFileNotGo:
		inv.setErr("usage", "not_go_file", why)
	case devCheckBadFileOutside:
		inv.setErr("usage", "file_outside_core_module", why)
	case devCheckBadPkgEmpty:
		inv.setErr("usage", "missing_target", why)
	default:
		inv.setErr("usage", "pkg_out_of_whitelist", why)
	}
}

// devCheckSyntaxModules —— `--syntax` 档认的两个模块（与 `--test` 档同一白名单）。
var devCheckSyntaxModules = []string{"core", "agent"}

// devCheckSyntaxModOf —— 首段是不是模块名（是 ⇒ 仓根相对形态）。
func devCheckSyntaxModOf(seg string) bool {
	for _, m := range devCheckSyntaxModules {
		if seg == m {
			return true
		}
	}
	return false
}

// devCheckSyntaxPkgTarget —— `--pkg` 归一成 (模块根, 包实参, 拒执类别)。
// 白名单判在**任何盘面 / 子进程动作之前**（拒执不该有副作用）。
func devCheckSyntaxPkgTarget(raw string) devCheckTargetTry {
	p := strings.TrimSpace(raw)
	if p == "" {
		return devCheckTargetTry{bad: devCheckBadPkgEmpty, why: "`--pkg` 给了空值"}
	}
	if strings.Contains(p, "...") {
		return devCheckTargetTry{bad: devCheckBadPkg, why: fmt.Sprintf("包 %q 含 `...` 通配 —— 本档不收全模块通配（要给具体子包，例：--pkg core/cmd/zerg）", raw)}
	}
	if strings.ContainsAny(p, "*?[") || strings.ContainsAny(p, " \t") {
		return devCheckTargetTry{bad: devCheckBadPkg, why: fmt.Sprintf("包 %q 含通配符或空白 —— 只收具体包路", raw)}
	}
	if filepath.IsAbs(p) || strings.HasPrefix(p, "~") {
		return devCheckTargetTry{bad: devCheckBadPkg, why: fmt.Sprintf("包 %q 是绝对路径 —— 只收仓根相对（`core/…` / `agent/…`）或 core 模块相对（`./cmd/zerg`）", raw)}
	}
	segs := []string{}
	for _, seg := range strings.Split(filepath.ToSlash(p), "/") {
		switch seg {
		case "", ".":
			continue
		case "..":
			return devCheckTargetTry{bad: devCheckBadPkg, why: fmt.Sprintf("包 %q 含 `..` —— 不许穿越到模块 / 仓之外", raw)}
		}
		segs = append(segs, seg)
	}
	if len(segs) == 0 {
		return devCheckTargetTry{bad: devCheckBadPkg, why: fmt.Sprintf("包 %q 指到仓根本身 —— 要给 `core/…` 或 `agent/…` 下的**具体子包**", raw)}
	}
	if devCheckSyntaxModOf(segs[0]) {
		if len(segs) == 1 {
			return devCheckTargetTry{bad: devCheckBadPkg, why: fmt.Sprintf("包 %q 是模块根 —— 那等于编整个 `%s` 模块（单包请给 `%s/<子包>`）", raw, segs[0], segs[0])}
		}
		return devCheckTargetTry{modDir: segs[0], pkgArg: "./" + strings.Join(segs[1:], "/")}
	}
	// 旧形态（`./cmd/zerg` / `cmd/zerg`）= core 模块相对 ⇒ 逐字保持（既有派单 / 脚本不必改口）。
	return devCheckTargetTry{modDir: "core", pkgArg: "./" + strings.Join(segs, "/")}
}

// devCheckSyntaxFileTarget —— `--file <仓内相对 .go 件>` 归一成 (模块根, 包实参, 拒执类别)。
// 包的粒度 = 该件所在目录（与 go 的包模型一致）：改一件就编它那一包。
func devCheckSyntaxFileTarget(raw string) devCheckTargetTry {
	f := filepath.ToSlash(strings.TrimSpace(raw))
	if f == "" {
		return devCheckTargetTry{bad: devCheckBadFileEmpty, why: "`--file` 给了空值（件名不许为空）"}
	}
	if !strings.HasSuffix(f, ".go") {
		return devCheckTargetTry{bad: devCheckBadFileNotGo, why: fmt.Sprintf("`--file %s` 不是 `.go` 件 —— 类型面只对 Go 源（别的面另有它的门）", raw)}
	}
	dir := filepath.ToSlash(filepath.Dir(f))
	for _, m := range devCheckSyntaxModules {
		if dir != m && !strings.HasPrefix(dir, m+"/") {
			continue
		}
		rest := strings.Trim(strings.TrimPrefix(dir, m), "/")
		if rest == "" || rest == "." {
			return devCheckTargetTry{modDir: m, pkgArg: "."}
		}
		return devCheckTargetTry{modDir: m, pkgArg: "./" + rest}
	}
	return devCheckTargetTry{bad: devCheckBadFileOutside, why: fmt.Sprintf("`--file %s` 不在 `core/` 或 `agent/` 模块下 —— 本命令只编这两个模块的 Go 包（别的模块另有它的门）", raw)}
}

// ---- `--test` 档：按「包 + 正则」跑 go test（**快验口** · 不是门的替身）----------------
//
// 形态：
//
//	zerg dev check --test --pkg <core/…|agent/…>[,<…>] [--run <正则>] [--timeout <时长>]
//
// 三条硬口径（缺一不可）：
//
//	① **白名单**：只收仓根下 `core/` 与 `agent/` 两个模块里的**具体子包**。`./...` / `...`、
//	   绝对路径、`..` 穿越、模块根本身（`core` / `agent`）、别的前缀（`shared` 等）一律 rc=2 ——
//	   快验口不许退化成「全仓/全模块跑」。
//	② **原样透传**：go test 的 stdout/stderr 直接接到本命令的 stdout/stderr —— **不捕获、不截尾、
//	   不摘要、不美化**。这是与 `dev test --pkg`（候选件验收集，只贴日志尾 4000 字）的分工：
//	   那一档是「记一份验收日志」，这一档是「当场看原文」。
//	③ **不算门**：本档只跑测试，零门禁判定。「门过了」仍只认 `gate run`；别拿本档的输出当门证据。
//
// rc：0 全过 · 1 有失败（含超时）· 2 用法错（白名单/互斥/坏正则/坏 --timeout）· 8 不给结论
// （仓根/模块/`go`/TMPDIR 缺 —— 环境坏不冒充代码判决）。
const (
	// devCheckTestDefaultTimeout —— 单包墙钟上限（`--timeout <时长>` 可调）。
	devCheckTestDefaultTimeout = 180 * time.Second
	// devCheckTestMaxTargets —— 一趟最多几个包（防「把快验口当全仓跑」）。
	devCheckTestMaxTargets = 32
)

// devCheckTestWhitelist —— `--test` 档认的模块前缀（只有 core / agent）。
var devCheckTestWhitelist = []string{"core", "agent"}

// cmdDevCheckTest —— `dev check --test` 的实现（多包 · 顺序跑 · 原样透传）。
func cmdDevCheckTest(inv *invocation, stdout, stderr io.Writer) int {
	// `--json` 与「原样透传」互斥：要结构化结果走 `dev test --pkg … --json`，别把原文塞进 JSON。
	if inv.jsonGiven {
		inv.setErr("usage", "json_not_supported_in_test_mode", "`--test` 档原样透传，不收 --json")
		fmt.Fprintf(stderr, "%s: `dev check --test` 把 go test 的输出**原样**透传 ⇒ 不提供 `--json`（要结构化结果用 `dev test --pkg … --json`）\n", progName)
		return exitUsage
	}
	// ① 包清单：`--pkg` 可重复，单个值里也认逗号分隔（`--pkg a,b`）。
	var raw []string
	for _, v := range inv.flagVals("--pkg") {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				raw = append(raw, p)
			}
		}
	}
	if len(raw) == 0 {
		inv.setErr("usage", "missing_pkg", "缺 --pkg")
		fmt.Fprintf(stderr, "%s: `dev check --test` 要 `--pkg <core/…|agent/…>`（可逗号分隔给多个，例：--pkg core/cmd/zerg,core/internal/task）\n", progName)
		return exitUsage
	}
	type devCheckTestTargetT struct{ modDir, pkgArg, label string }
	var targets []devCheckTestTargetT
	seen := map[string]bool{}
	for _, p := range raw {
		modDir, pkgArg, why := devCheckTestTarget(p)
		if why != "" {
			inv.setErr("usage", "pkg_out_of_whitelist", why)
			fmt.Fprintf(stderr, "%s: %s ⇒ 退码 2\n", progName, why)
			fmt.Fprintf(stderr, "  白名单：`core/…` 与 `agent/…` 下的**具体子包**（不收 `./...` / 模块根 / 绝对路径 / `..`）\n")
			return exitUsage
		}
		key := modDir + "\x00" + pkgArg
		if seen[key] {
			continue
		}
		seen[key] = true
		label := modDir
		if rel := strings.TrimPrefix(pkgArg, "./"); rel != "." {
			label = modDir + "/" + rel
		}
		targets = append(targets, devCheckTestTargetT{modDir, pkgArg, label})
	}
	if len(targets) > devCheckTestMaxTargets {
		inv.setErr("usage", "too_many_pkgs", fmt.Sprintf("%d 个包超过上限 %d", len(targets), devCheckTestMaxTargets))
		fmt.Fprintf(stderr, "%s: 一趟最多 %d 个包（收到 %d 个）—— 快验口不是全仓跑，分几趟来\n", progName, devCheckTestMaxTargets, len(targets))
		return exitUsage
	}
	// ② `--run` 先编译：坏正则属**用法错**（2），不问 go 要一句听不懂的报错。
	runRE := strings.TrimSpace(inv.flagVal("--run"))
	if runRE != "" {
		if _, err := regexp.Compile(runRE); err != nil {
			inv.setErr("usage", "bad_run_regex", err.Error())
			fmt.Fprintf(stderr, "%s: `--run` 正则编译不过：%v ⇒ 退码 2\n", progName, err)
			return exitUsage
		}
	}
	// ③ `--timeout` 收 `30s` / `2m` / 裸数字（按秒读）—— 与全局墙钟**同一个取值口**
	//    （`parseWallclock` · 先例 `fs run` / `web fetch`）。到点 ⇒ 本档自判 1 并点名包。
	//    ★ 同一个值在派发层还套了一层墙钟（到点 ⇒ 11 · 见 `main.go` 那条注释）。两边撞上时
	//    先说话的是墙钟、而且不点名 —— 所以本档在**开跑每个包之前**先用 `wallclockPinVerdict`
	//    把那句「包 X 超时 ⇒ 1」钉进去（墙钟读到钉了结论就交回 1，不覆盖成 11 · `GAP-20261029-15`
	//    同一条口径）；包跑完即撤钉，不跨包。
	timeout := devCheckTestDefaultTimeout
	wallclockArmed := inv.hasFlag("--timeout")
	if wallclockArmed {
		d, werr := parseWallclock(inv.flagVal("--timeout"))
		if werr != nil {
			inv.setErr("usage", "bad_timeout", werr.Error())
			fmt.Fprintf(stderr, "%s: %v ⇒ 退码 2\n", progName, werr)
			return exitUsage
		}
		timeout = d
	}
	// ④ 仓根 / 模块 / `go` / TMPDIR：读不到 ⇒ 8（不给结论 · 不猜）。
	root := repoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 不给结论（退码 8）\n", progName)
		fmt.Fprintf(stderr, "下一步：cd <仓根> 再跑，或 export ZERG_REPO=<仓根>\n")
		return exitBlocked
	}
	modAbs := map[string]string{}
	for _, t := range targets {
		if _, ok := modAbs[t.modDir]; ok {
			continue
		}
		abs := filepath.Join(root, t.modDir)
		if st, err := os.Stat(abs); err != nil || !st.IsDir() {
			inv.setErr("blocked", "module_dir_absent", "模块目录不在")
			fmt.Fprintf(stderr, "%s: 模块目录不在（%s）⇒ 不给结论（退码 8）\n", progName, t.modDir)
			fmt.Fprintf(stderr, "下一步：zerg repo status（确认模块目录在盘）\n")
			return exitBlocked
		}
		if st, err := os.Stat(filepath.Join(abs, "go.mod")); err != nil || st.IsDir() {
			inv.setErr("blocked", "module_file_absent", "模块根的 go.mod 不在")
			fmt.Fprintf(stderr, "%s: `%s/go.mod` 不在盘上 ⇒ 不给结论（退码 8 · 不猜模块根）\n", progName, t.modDir)
			fmt.Fprintf(stderr, "下一步：zerg repo status（确认仓根与 core/go.mod 在盘）\n")
			return exitBlocked
		}
		modAbs[t.modDir] = abs
	}
	if _, err := exec.LookPath("go"); err != nil {
		inv.setErr("blocked", "go_absent", "本机没有 go")
		fmt.Fprintf(stderr, "%s: 本机没有 `go` ⇒ 跑不了测（不给结论 · 退码 8）\n", progName)
		fmt.Fprintf(stderr, "下一步：go version（先确认本机 Go 可用）\n")
		return exitBlocked
	}
	env, ok := devCheckTestEnv(stderr)
	if !ok {
		inv.setErr("blocked", "tmpdir_absent", "本机拿不到可用 TMPDIR")
		fmt.Fprintf(stderr, "下一步：go version（先确认本机 Go 可用）\n")
		return exitBlocked
	}
	// ⑤ 逐包顺序跑（**不并发**：输出要能按包读完，混着刷就没法看原文了）。
	failed := 0
	for _, t := range targets {
		if wallclockArmed {
			wallclockClearVerdict() // 上一包的钉不跨包（下一行 One 里会重新钉）
		}
		if len(targets) > 1 {
			fmt.Fprintf(stderr, "%s: → go test %s\n", progName, t.label)
		}
		switch rc := devCheckTestOne(modAbs[t.modDir], t.pkgArg, t.label, runRE, timeout, wallclockArmed, env, stdout, stderr); rc {
		case exitOK:
		case exitBlocked:
			inv.setErr("blocked", "go_test_not_started", "`go test` 起不来")
			fmt.Fprintf(stderr, "下一步：go version（先确认本机 Go 可用）\n")
			return exitBlocked
		default:
			failed++
		}
	}
	// ★ 循环走完**不撤钉**：墙钟到点那一支是「先杀子进程树、再读钉」—— 本命令收尾（撤钉）
	//    往往比它那时的 `childTreeGone` 轮询还快，撤早了它就退回「11 · 不点名」。钉留到下一次
	//    命令开始时由派发层自己清（`wallclockGuard` 第一行就 `wallclockClearVerdict`）。
	if failed > 0 {
		inv.setErr("failed", "tests_failed", fmt.Sprintf("%d/%d 个包 go test 不过", failed, len(targets)))
		fmt.Fprintf(stderr, "%s: 有 FAIL —— %d/%d 个包没过（上面是 go test 原文 · 未删改）⇒ 退码 1\n", progName, failed, len(targets))
		return exitFail
	}
	fmt.Fprintf(stderr, "%s: %d 个包 go test 全过（-count=1 · 超时 %s · 原文见上）\n", progName, len(targets), timeout)
	return exitOK
}

// devCheckTestTarget —— 把 `--pkg` 的值归一成 (模块根, go test 的包实参)；越界 ⇒ 非空理由。
// 白名单判在**任何盘面动作之前**（不先 stat 再拒：拒执不该有副作用）。
func devCheckTestTarget(raw string) (modDir, pkgArg, why string) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", "", "包名为空"
	}
	if strings.Contains(p, "...") {
		return "", "", fmt.Sprintf("包 %q 含 `...` 通配 —— 本档不收全仓/全模块通配（要给具体子包，例：core/cmd/zerg）", raw)
	}
	if strings.ContainsAny(p, "*?[]") || strings.ContainsAny(p, " \t") {
		return "", "", fmt.Sprintf("包 %q 含通配符或空白 —— 只收具体包路", raw)
	}
	p = filepath.ToSlash(p)
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~") || filepath.IsAbs(p) {
		return "", "", fmt.Sprintf("包 %q 是绝对路径 —— 只收**仓根相对**的包路（`core/…` / `agent/…`）", raw)
	}
	parts := strings.Split(p, "/")
	clean := make([]string, 0, len(parts))
	for _, seg := range parts {
		switch seg {
		case "", ".":
			continue
		case "..":
			return "", "", fmt.Sprintf("包 %q 含 `..` —— 不许穿越到模块外/仓外", raw)
		}
		clean = append(clean, seg)
	}
	if len(clean) == 0 {
		return "", "", fmt.Sprintf("包 %q 指到仓根本身 —— 要给 `core/…` 或 `agent/…` 下的**具体子包**", raw)
	}
	head := clean[0]
	allowed := false
	for _, w := range devCheckTestWhitelist {
		if head == w {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", "", fmt.Sprintf("包 %q 不在白名单（只许 `core/…` 与 `agent/…`）", raw)
	}
	rest := clean[1:]
	if len(rest) == 0 {
		return "", "", fmt.Sprintf("包 %q 是模块根 —— 那等于跑整个 `%s` 模块（快验口不收全模块；要跑整个模块请走门/`dev test`）", raw, head)
	}
	return head, "./" + strings.Join(rest, "/"), ""
}

// devCheckTestEnv —— 必带**可用的** TMPDIR（`go` 建 work dir 要用）；拿不到 ⇒ ok=false（不给结论）。
func devCheckTestEnv(stderr io.Writer) ([]string, bool) {
	env, note := devRunEnv()
	if note != "" {
		fmt.Fprintf(stderr, "%s: %s\n", progName, note)
	}
	for _, kv := range env {
		if strings.HasPrefix(kv, "TMPDIR=") {
			if d := strings.TrimPrefix(kv, "TMPDIR="); d != "" {
				if st, err := os.Stat(d); err == nil && st.IsDir() {
					return env, true
				}
			}
		}
	}
	alt := devRunFallbackTempDir()
	if alt == "" {
		fmt.Fprintf(stderr, "%s: 本机拿不到可用 TMPDIR（`go` 会在 creating work dir 就死）⇒ 不给结论（退码 8）\n", progName)
		return nil, false
	}
	return append(env, "TMPDIR="+alt), true
}

// devCheckTestOne 跑一个包的 `go test`：stdout/stderr **直连**给调用方（零捕获 · 零改写）。
// 超时 ⇒ 1 并**点名**包；`go` 起不来 ⇒ 8（环境坏不冒充「测不过」）。
func devCheckTestOne(dir, pkgArg, label, runRE string, timeout time.Duration, wallclockArmed bool, env []string, stdout, stderr io.Writer) int {
	args := []string{"test", "-count=1"}
	if runRE != "" {
		args = append(args, "-run", runRE)
	}
	args = append(args, pkgArg)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	cmd.Env = env
	// ★ 原样透传：直接把本命令的 writer 交给子进程 —— 不经过任何 buffer。
	cmd.Stdout, cmd.Stderr = stdout, stderr
	// ★ 超时要杀**整组**：`go test` 自己会起 `<包>.test` 子进程，只杀 go 会在盘上留一个跑着的测试二进制。
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 5 * time.Second
	// ★ 墙钟那一路也要「1 · 点名包」：开跑前把本包的判词钉进去（墙钟到点读到钉了结论 ⇒ 交回 1，
	//   不覆盖成 11）；本包跑完即撤钉（不跨包 —— 下一包会重新钉）。
	//    ★ 不在本函数里撤钉：墙钟到点后它自己还要先杀子进程树、再读这枚钉（那几步要几十毫秒），
	//    在这儿 defer 撤就等于没钉成。撤钉点放在**下一个包开跑之前**（见调用侧的循环）。
	if wallclockArmed {
		wallclockPinVerdict(exitFail, fmt.Sprintf("包 %s 没跑完（墙钟到点）", label))
	}
	// 让**全局**墙钟（`--timeout`）与 Ctrl-C 也收得走这个子进程（先例：`archive_mount` / `build_wall`）。
	// 不收 ⇒ 本命令被判超时退出后，`go test` 会留在后台接着跑（盘上多个跑着的测试二进制）。
	runningChild = cmd
	defer func() { runningChild = nil }()
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		return nil
	}
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		fmt.Fprintf(stderr, "\n%s: ★ 超时（%s）—— 包 %s 没跑完 ⇒ 判 FAIL（退码 1）；`--timeout <时长>` 可调\n", progName, timeout, label)
		return exitFail
	}
	if err != nil {
		if _, ok := err.(*exec.ExitError); ok {
			// go test 的退码（1 = 有 FAIL / 2 = 编译不过）与「被信号打死」在本档一律算**红**（1）；
			// 具体原因就在上面对外透传的原文里，不再二次解释。
			return exitFail
		}
		fmt.Fprintf(stderr, "%s: `go test %s` 起不来（%v）⇒ 不给结论（退码 8）\n", progName, label, err)
		fmt.Fprintf(stderr, "下一步：go version（先确认本机 Go 可用）\n")
		return exitBlocked
	}
	return exitOK
}

func cmdDevDiff(inv *invocation, stdout, stderr io.Writer) int {
	// ★ 2026-11-05（本单 · `work diff --file` 不过滤）：`--file` / `--staged` / `--stat` /
	//   `--max-chars` 全在**名表**里 ⇒ 框架已把值收进 `inv.kv`，`inv.args` 里**根本不出现**。
	//   旧实现扫 `inv.args` 找 `--file` ⇒ `files` 恒空 ⇒ 传了 `--file` 照样列全量；
	//   `--staged` 同病（静默落回未暂存面）。取值只认 `inv.kv`：
	//   `flagVals` = **可重复**旗标的全部值（先给先留），`hasFlag` = 「给过没有」。
	maxChars := 30000
	if v := strings.TrimSpace(inv.flagVal("--max-chars")); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			maxChars = n
		}
	}
	files := trimAll(inv.flagVals("--file"))
	staged := inv.hasFlag("--staged")
	// ★ 2026-11-04：`--max-chars` 必须为正 —— 0/负数会让「超预算落盘」的分支永不触发、
	//   却又不报错（悄悄把整份 diff 打满屏幕）⇒ 按用法错在**取数之前**判掉。
	if maxChars <= 0 {
		inv.setErr("usage", "bad_flag", "--max-chars 必须为正")
		fmt.Fprintf(stderr, "%s: `--max-chars` 必须为正（收到 %d）：0 会让「超预算落盘」的分支永不触发、却又不报错 ⇒ 用法错（退码 2）\n", progName, maxChars)
		return exitUsage
	}

	root := repoRoot()
	if root == "" {
		inv.setErr("failed", "dev_op_failed", "解析不到仓根")
		return exitFail
	}
	coreDir := filepath.Join(root, "core")

	// ★ 本单：`--file` 必须**真过滤**。旧实现把每枚 `--` 单独 append、`--stat` 又落在 `--`
	//   之后 ⇒ 即便读到件名，git 也把 `--stat` 当成 pathspec（形态本身是坏的）。
	//   现在：件先归成「仓根相对 + 存在性点名」，pathspec 用 `:/<rel>`（**仓根相对**，
	//   与 cwd=core/ 解耦，✗ 不会被解释成 core/core/…），旗标一律排在 `--` 之前。
	specs, ok := devDiffPathspecs(root, files, inv, stderr)
	if !ok {
		return exitUsage
	}

	args := []string{"diff"}
	if staged {
		args = append(args, "--staged")
	}
	args = append(args, "--stat")
	if len(specs) > 0 {
		args = append(args, "--")
		args = append(args, specs...)
	}

	out, err := gitRun(coreDir, args...)
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			if code := ee.ExitCode(); code != 0 && code != 1 {
				inv.setErr("failed", "dev_op_failed", "git diff 退出码 "+strconv.Itoa(code))
				return exitFail
			}
		} else {
			inv.setErr("failed", "dev_op_failed", err.Error())
			return exitFail
		}
	}
	if out == "" {
		return exitOK
	}

	if len(out) > maxChars {
		tmp, err := os.CreateTemp("", "dev-diff-*.txt")
		if err != nil {
			inv.setErr("failed", "dev_op_failed", err.Error())
			return exitFail
		}
		path := tmp.Name()
		if _, err := tmp.WriteString(out); err != nil {
			tmp.Close()
			os.Remove(path)
			inv.setErr("failed", "dev_op_failed", err.Error())
			return exitFail
		}
		tmp.Close()
		fmt.Fprintf(stdout, "内容超过 %d 字符，已落盘: %s\n", maxChars, path)
		fmt.Fprint(stdout, truncateDisplay(out, 2000))
		return exitOK
	}

	fmt.Fprint(stdout, out)
	return exitOK
}

// devDiffPathspecs 把 `--file` 的值归一成「仓根相对 pathspec」并对**不存在的件点名**。
//
// 为什么要有这一步（本单）：题面要求「--file 真过滤 · 可多次 · 不存在的件 ⇒ 点名 + rc=2
// （✗ 静默返回空）」。三条口径：
//
//	① 仓内**相对**与仓内**绝对**都收；绝对落在仓根外 ⇒ 越界（用法错 2，不下探）。
//	② 存在性 = 「git 已跟踪」（`ls-files --error-unmatch` 命中即算 —— 已删除但在 HEAD 里的件
//	   也是**合法改动**，✗ 按不存在杀）**或** 盘上真有（未跟踪新件）。
//	③ pathspec 一律 `:/<rel>`（git 的 `top` magic）—— 与 `cwd=core/` 解耦：裸相对路径在
//	   core/ 下会被解成 `core/core/…`，静默零命中（那是「过滤了但永远空」的假绿）。
func devDiffPathspecs(root string, files []string, inv *invocation, stderr io.Writer) ([]string, bool) {
	specs := make([]string, 0, len(files))
	seen := make(map[string]bool, len(files))
	var outside, missing []string
	for _, raw := range files {
		rel := raw
		if filepath.IsAbs(raw) {
			r, err := filepath.Rel(root, raw)
			if err != nil {
				outside = append(outside, raw)
				continue
			}
			rel = r
		}
		rel = filepath.Clean(rel)
		if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			outside = append(outside, raw)
			continue
		}
		if !devDiffFileKnown(root, rel) {
			missing = append(missing, raw)
			continue
		}
		if seen[rel] {
			continue
		}
		seen[rel] = true
		specs = append(specs, ":/"+filepath.ToSlash(rel))
	}
	if len(outside) > 0 || len(missing) > 0 {
		var detail []string
		if len(outside) > 0 {
			detail = append(detail, "越出仓根:"+strings.Join(outside, "·"))
			fmt.Fprintf(stderr, "%s: `--file` 越出仓根 %s：%s ⇒ 用法错（退码 2 · 不猜、不改道）\n",
				progName, root, strings.Join(outside, " · "))
		}
		if len(missing) > 0 {
			detail = append(detail, "找不到:"+strings.Join(missing, "·"))
			fmt.Fprintf(stderr, "%s: `--file` 找不到这些件：%s ⇒ 用法错（退码 2 · ✗ 静默返回空）\n",
				progName, strings.Join(missing, " · "))
		}
		inv.setErr("usage", "bad_file_path", strings.Join(detail, " · "))
		return nil, false
	}
	return specs, true
}

// devDiffFileKnown —— 一件在仓里「算不算存在」：已跟踪（含已删 / 已暂存的删除）或盘上真有。
func devDiffFileKnown(root, rel string) bool {
	if _, err := gitRun(root, "ls-files", "--error-unmatch", "--", rel); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(root, rel)); err == nil {
		return true
	}
	return false
}

// cmdDevRun —— `zerg work run`：跑 test / vet / build 并把判决结构化转出。
//
// ★ 与 `dev check --syntax` 的边界（对话里只留一套口径，GAP-20261101-09）：
//
//	· 只问「编不编得过 / 类型面过不过」⇒ `zerg dev check --syntax [--pkg ./x]`（逐包 rc · 零制品）；
//	· 要跑用例、要 `-run` 正则、要「跑了几个用例」的读数 ⇒ 本命令 `--test`；
//	· 两条路的 build 判决同源（都是 `go build -o /dev/null`）⇒ ✗ 不另开 `dev build`（同一判决两个入口必分叉）。
//
// ★ 2026-11-04 实测三条纠错：
//
//	① **`--vet` 不许带 `-json`**：`go vet -json` 即使报了诊断也**退 0**（实测 `go vet .` rc=1 而
//	   `go vet -json .` rc=0），而下面的解析器只认 test2json 的 action 流 ⇒ vet 有发现也判「通过」＝**假绿**。
//	② **`--build` 不许把制品写进 `core/`**：`go build ./cmd/zerg`（单包 main）会把可执行文件落在
//	   当前目录 ⇒ 工作树被污染（脏件会进提交、进门）。非 `...` 形态一律 `-o /dev/null`。
//	③ **TMPDIR 指到不可用目录**（lane / env 残留）时 `go` 在 `creating work dir` 一步就失败 ⇒ 那是
//	   **环境坏**、不是代码坏；本命令回落到系统临时根并出声，✗ 不让它冒充「编译不过」。
//
// lastNegCtlErr —— 负控环境变量有错时的原文（✗ 静默：由 cmdDevRun 打到 stderr）。
var lastNegCtlErr string

func cmdDevRun(inv *invocation, stdout, stderr io.Writer) int {
	lastNegCtlErr = ""
	var mode, pkg string
	var runPattern string
	for i := 0; i < len(inv.args); i++ {
		a := inv.args[i]
		switch {
		case a == "--test":
			mode = "test"
		case a == "--vet":
			mode = "vet"
		case a == "--build":
			mode = "build"
		case a == "--pkg":
			// ★ 空格形：值在**紧邻的下一个**位置（原实现写死 inv.args[1] ⇒ 拿到的是旗标自己）。
			if i+1 < len(inv.args) {
				pkg = inv.args[i+1]
				i++
			}
		case strings.HasPrefix(a, "--pkg="):
			pkg = strings.TrimPrefix(a, "--pkg=")
		case a == "--run":
			if i+1 < len(inv.args) {
				runPattern = inv.args[i+1]
				i++
			}
		case strings.HasPrefix(a, "--run="):
			runPattern = strings.TrimPrefix(a, "--run=")
		default:
			fmt.Fprintf(stderr, "%s: 未知 flag `%s`\n", progName, a)
			return exitUsage
		}
	}
	// ★ `--pkg` / `--run` 是**名表内的取值旗标** ⇒ 框架已收进 inv.flagVal，inv.args 里根本不出现；
	//   `--test/--vet/--build` 是布尔旗标 ⇒ 走 hasFlag。
	if v := strings.TrimSpace(inv.flagVal("--pkg")); v != "" {
		pkg = v
	}
	if v := strings.TrimSpace(inv.flagVal("--run")); v != "" {
		runPattern = v
	}
	if v := strings.TrimSpace(inv.flagVal("--neg-file")); v != "" {
		os.Setenv("ZERG_NEG_FILE", v)
	}
	if v := strings.TrimSpace(inv.flagVal("--neg-find")); v != "" {
		os.Setenv("ZERG_NEG_FIND", v)
	}
	if v := strings.TrimSpace(inv.flagVal("--neg-replace")); v != "" {
		os.Setenv("ZERG_NEG_REPLACE", v)
	}
	if mode == "" {
		switch {
		case inv.hasFlag("--vet"):
			mode = "vet"
		case inv.hasFlag("--build"):
			mode = "build"
		default:
			mode = "test"
		}
	}
	if pkg == "" {
		pkg = "./..."
	}

	// 模块根固定 core/（对话里的模型常站在仓根/别处跑 ⇒ 不钉死会撞 `no Go files`）。
	root := repoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 不给结论（退码 %d）\n", progName, exitBlocked)
		fmt.Fprintf(stderr, "下一步：cd <仓根> 再跑，或 export ZERG_REPO=<仓根>\n")
		return exitBlocked
	}
	coreDir := filepath.Join(root, "core")
	if st, err := os.Stat(filepath.Join(coreDir, "go.mod")); err != nil || st.IsDir() {
		inv.setErr("blocked", "core_module_absent", "core/ 模块不在盘上")
		fmt.Fprintf(stderr, "%s: core/go.mod 不在盘上（%s）⇒ 不给结论（退码 %d · 不猜）\n", progName, coreDir, exitBlocked)
		fmt.Fprintf(stderr, "下一步：zerg repo status（确认仓根与 core/go.mod 在盘）\n")
		return exitBlocked
	}

	if lastNegCtlErr != "" {
		fmt.Fprintf(stderr, "负控：%s\n", lastNegCtlErr)
	}
	// ★ 2026-12-14（Mr2109 拍 · S1 治本 A）：`zerg work run --cmd "<shell>"`。
	//   背景：任务判据**首词必须是 `zerg`** ⇒ `go test`/`grep` 之类命令原来写不进去；
	//   而工具面又恒禁 `; | & < > $()` ⇒ 模型只能拿 zerg 旗标硬凑、反复 rc=2。
	//   这一档：整条 shell 交 /bin/sh -c，工作目录固定**仓根**（模型常写 `cd core && go test ./...`）。
	//   退出码：0 = 成功；非 0 = 原样返回；超时 124（与 timeout(1) 同义）。
	if cmdStr := strings.TrimSpace(inv.flagVal("--cmd")); cmdStr != "" {
		timeout := 10 * time.Minute
		if v := strings.TrimSpace(inv.flagVal("--test-timeout")); v != "" {
			if d, err := time.ParseDuration(v); err == nil && d > 0 {
				timeout = d
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		c := exec.CommandContext(ctx, "/bin/sh", "-c", cmdStr)
		c.Dir = root
		c.Env = os.Environ()
		out, err := c.CombinedOutput()
		rc := 0
		if err != nil {
			rc = 1
			if ee, ok := err.(*exec.ExitError); ok {
				rc = ee.ExitCode()
			}
			if ctx.Err() == context.DeadlineExceeded {
				rc = devCheckTimeoutRC
			}
		}
		fmt.Fprintf(stdout, "%s", string(out))
		if len(out) > 0 && out[len(out)-1] != '\n' {
			fmt.Fprintln(stdout)
		}
		fmt.Fprintf(stdout, "[work run --cmd] rc=%d\n", rc)
		if rc != 0 {
			inv.setErr("failed", "work_cmd_nonzero", fmt.Sprintf("--cmd 退 %d", rc))
		}
		return rc
	}
	// ★ 2026-12-14（实测 · tasks rc=2 刷屏的根）：`--pkg cmd/zerg` 这种**裸相对路径**会被 go 当成
	//   import path 去找 ⇒ 报 `package cmd/zerg is not in std` ⇒ 判据永远不过、任务空转。
	//   实测：`--pkg cmd/zerg` 构建失败；`--pkg ./cmd/zerg` 通过（6 用例绿）。
	//   口径：裸相对路径（或 core/ 前缀）且 <core>/<pkg> 是目录 ⇒ 自动归一成 `./…`（宽容，不误伤全名）。
	switch {
	case strings.HasPrefix(pkg, "core/"):
		if st, err := os.Stat(filepath.Join(coreDir, strings.TrimPrefix(pkg, "core/"))); err == nil && st.IsDir() {
			pkg = "./" + strings.TrimPrefix(pkg, "core/")
		}
	case pkg != "" && !strings.HasPrefix(pkg, "./") && !strings.HasPrefix(pkg, "/") && !strings.HasPrefix(pkg, "github.com/"):
		if st, err := os.Stat(filepath.Join(coreDir, pkg)); err == nil && st.IsDir() {
			pkg = "./" + pkg
		}
	}
	env, tmpNote := devRunEnv()
	if tmpNote != "" {
		fmt.Fprintf(stderr, "%s: %s\n", progName, tmpNote)
	}
	// ★ 2026-11-21：测速两枚旗标（`--count` / `--test-timeout`）。
	//   病：`work run` 原来固定不带 `-count`（go 会吃缓存 ⇒ 测速读到假的快）与 `-timeout`
	//   （go test 默认 10m ⇒ 慢包被误杀）。两枚都只在**显式给了**才透传，默认行为一字不改。
	countArg := strings.TrimSpace(inv.flagVal("--repeat"))
	if countArg != "" {
		if n, e := strconv.Atoi(countArg); e != nil || n <= 0 {
			inv.setErr("usage", "bad_flag_value", "--repeat 只收正整数")
			fmt.Fprintf(stderr, "%s: `--repeat` 只收正整数，给的是 %q ⇒ 退码 2\n", progName, countArg)
			return exitUsage
		}
	}
	testTimeoutArg := strings.TrimSpace(inv.flagVal("--test-timeout"))
	if testTimeoutArg != "" {
		if _, e := time.ParseDuration(testTimeoutArg); e != nil {
			inv.setErr("usage", "bad_flag_value", "--test-timeout 要 Go 时长（如 20m）")
			fmt.Fprintf(stderr, "%s: `--test-timeout` 要 Go 时长（例 20m / 90s），给的是 %q ⇒ 退码 2\n", progName, testTimeoutArg)
			return exitUsage
		}
	}
	goArgs := devRunGoArgs(mode, pkg, runPattern)
	if mode == "test" {
		if countArg != "" {
			goArgs = append(goArgs[:len(goArgs)-1], "-count", countArg, goArgs[len(goArgs)-1])
		}
		if testTimeoutArg != "" {
			goArgs = append(goArgs[:len(goArgs)-1], "-timeout", testTimeoutArg, goArgs[len(goArgs)-1])
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), devCheckTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", goArgs...)
	cmd.Dir = coreDir
	cmd.Env = env
	var eb strings.Builder
	cmd.Stdout = &eb
	cmd.Stderr = &eb
	err := cmd.Run()
	raw := eb.String()

	if ctx.Err() == context.DeadlineExceeded {
		fmt.Fprintf(stderr, "%s: 超时（%s）—— 不给结论（退码 %d）\n", progName, devCheckTimeout, exitBlocked)
		fmt.Fprintf(stderr, "下一步：zerg dev check --test --pkg core/cmd/zerg --run <正则>（收窄后重跑）\n")
		return exitBlocked
	}

	if mode == "test" {
		return devRunReportTest(inv, stdout, stderr, pkg, runPattern, raw, err)
	}

	// ---- build / vet：plain 输出，按 rc 判；失败只回「最后 20 行 + FAIL 行」 ----
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			inv.setErr("failed", "run_failed", fmt.Sprintf("go %s 退码 %d", mode, ee.ExitCode()))
			fmt.Fprintf(stderr, "%s: %s不过 —— `go %s -mod=mod %s` 退码 %d\n%s",
				progName, devRunModeName(mode), mode, pkg, ee.ExitCode(), devRunTail(raw))
			return exitFail
		}
		fmt.Fprintf(stderr, "%s: 起不了 `go`：%v —— 不给结论（退码 %d）\n", progName, err, exitBlocked)
		fmt.Fprintf(stderr, "下一步：go version（先确认本机 Go 可用）\n")
		return exitBlocked
	}
	if mode == "build" {
		fmt.Fprintf(stdout, "%s: 构建通过 —— %s（制品丢 /dev/null · 零制品）\n", progName, pkg)
		return exitOK
	}
	fmt.Fprintf(stdout, "%s: 检查通过 —— %s（go vet · 无诊断）\n", progName, pkg)
	return exitOK
}

// devRunReportTest —— test 档的判决（test2json action 流）。
//
// ★ 2026-11-04 实测两条判词病（都是对话里的模型自验时会踩的）：
//
//	① 旧实现把 test / vet / build 三档都交给 test2json 解析器出结论 ⇒ vet 有诊断（`go vet` 退 1）
//	   却落进「0 个用例」分支报「通过」＝**假绿**；
//	② 「测试包编不过」与「`-run` 没匹配」共用同一个 0 用例判词 ⇒ 改法被带偏。
//
// 故此处先判 build-fail 再判 0 用例；且 build / vet 档在 cmdDevRun 里就按 rc 判，不进本函数。
// 注：test2json 的键是**大写无 tag**（`Action/Test/Output/FailedBuild`）——字段按原样声明，✗ 别加小写 json tag。
func devRunReportTest(inv *invocation, stdout, stderr io.Writer, pkg, runPattern, raw string, err error) int {
	type action struct {
		Action      string
		Package     string
		Test        string
		Output      string
		FailedBuild string
	}
	var acts []action
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var a action
		if json.Unmarshal([]byte(line), &a) != nil {
			continue
		}
		acts = append(acts, a)
	}

	builtFailed := false
	testFailed := false
	runCount := 0
	var compileOut strings.Builder
	outputs := map[string]*strings.Builder{}
	var failOrder []string
	for _, a := range acts {
		if a.FailedBuild != "" || a.Action == "build-fail" {
			builtFailed = true
		}
		if a.Action == "build-output" {
			compileOut.WriteString(a.Output)
		}
		if a.Test != "" && a.Action == "output" {
			if outputs[a.Test] == nil {
				outputs[a.Test] = &strings.Builder{}
			}
			outputs[a.Test].WriteString(a.Output)
		}
		switch a.Action {
		case "pass", "skip":
			if a.Test != "" {
				runCount++
			}
		case "fail":
			if a.Test != "" {
				runCount++
				testFailed = true
				failOrder = append(failOrder, a.Test)
			}
		}
	}

	// ① 测试包编不过：先说真话（别被下面的 0 用例闸吞掉）。
	if builtFailed {
		inv.setErr("failed", "build_failed", "构建失败")
		digest := devRunTail(compileOut.String())
		if strings.TrimSpace(compileOut.String()) == "" {
			digest = devRunTail(raw)
		}
		fmt.Fprintf(stderr, "%s: 构建失败（测试包编不过 · 不是「-run 没匹配」）\n%s", progName, digest)
		return exitFail
	}
	// ② 起不来 go / 工具链异常：不给结论。
	if err != nil && runCount == 0 {
		if ee, ok := err.(*exec.ExitError); ok {
			inv.setErr("failed", "test_failed", fmt.Sprintf("go test 退码 %d", ee.ExitCode()))
			fmt.Fprintf(stderr, "%s: `go test -mod=mod %s` 退码 %d\n%s", progName, pkg, ee.ExitCode(), devRunTail(raw))
			return exitFail
		}
		fmt.Fprintf(stderr, "%s: 起不了 `go`：%v —— 不给结论（退码 %d）\n", progName, err, exitBlocked)
		fmt.Fprintf(stderr, "下一步：go version（先确认本机 Go 可用）\n")
		return exitBlocked
	}
	// ③ `-run` 没匹配到用例 ⇒ go test 退 0（假绿）⇒ 0 条必须报失败。
	if runCount == 0 {
		inv.setErr("failed", "zero_cases", "跑了 0 个用例")
		fmt.Fprintf(stderr, "%s: 跑了 0 个用例（`-run`=%q 没匹配到任何用例 / 该包没有测试用例）—— 假绿，退码 %d\n",
			progName, runPattern, exitFail)
		return exitFail
	}
	// ④ 用例失败：按用例给最后几行（test2json 把每个用例的输出挂在 Action=output 上）。
	if testFailed {
		inv.setErr("failed", "test_failed", "用例失败")
		var b strings.Builder
		for _, name := range failOrder {
			b.WriteString("  --- FAIL: " + name + "\n")
			if sb := outputs[name]; sb != nil {
				b.WriteString(devRunTail(sb.String()))
			}
		}
		fmt.Fprintf(stderr, "%s: 用例失败（%d 个）\n%s", progName, len(failOrder), b.String())
		return exitFail
	}
	if err != nil {
		inv.setErr("failed", "test_failed", "go test 非零退")
		fmt.Fprintf(stderr, "%s: `go test` 非零退但无失败用例 ⇒ 不给通过（退码 %d）\n%s", progName, exitFail, devRunTail(raw))
		return exitFail
	}

	fmt.Fprint(stdout, devRunPassLine(progName, runCount, runPattern))
	return exitOK
}

// devRunModeName —— 人面叫法（✗ 别把 test 的「跑了 N 个用例」套到 build / vet 上）。
func devRunModeName(mode string) string {
	switch mode {
	case "build":
		return "构建"
	case "vet":
		return "检查"
	}
	return "测试"
}

// devRunGoArgs —— `work run` 的 go argv。三条实测口径见 cmdDevRun 件头 ①②③。
func devRunGoArgs(mode, pkg, runPattern string) []string {
	switch mode {
	case "vet":
		// ✗ 不带 `-json`：`go vet -json` 有诊断也退 0（假绿）。
		return []string{"vet", "-mod=mod", pkg}
	case "build":
		args := []string{"build", "-mod=mod"}
		if !strings.Contains(pkg, "...") {
			// 单包（尤其 main 包）会把制品写进 cwd ⇒ 只取判决、零制品。
			args = append(args, "-o", os.DevNull)
		}
		return append(args, pkg)
	}
	args := []string{"test", "-mod=mod", "-json"}
	if ov, ovErr := negCtlOverlayArgs(); ovErr != nil {
		lastNegCtlErr = ovErr.Error()
	} else if len(ov) > 0 {
		args = append(args, ov...)
	}
	if runPattern != "" {
		args = append(args, "-run", runPattern)
	}
	return append(args, pkg)
}

// devRunQuietTelemetry —— ★ 2026-12-10（门131 破承诺 · BLK3）：`dev test` 声明「默认档零写盘」，
// 但裸跑实测写了 15669 件，全是 `$HOME/Library/Application Support/go/telemetry/**` 的
// go 工具链遥测计数文件 —— 不是被测代码写的，是**子进程 go 自己写的**。
// 治法是压住子进程的遥测落点（不是放宽盘点声明去迁就）：
//
//	GOTELEMETRY=off        关掉遥测数据收集/上报
//	GOTELEMETRYDIR=<临时>  即便有计数也落在临时目录，不碰 $HOME
func devRunQuietTelemetry(env []string) []string {
	dir := filepath.Join(os.TempDir(), "zerg-go-telemetry")
	out := make([]string, 0, len(env)+2)
	for _, kv := range env {
		if strings.HasPrefix(kv, "GOTELEMETRY=") || strings.HasPrefix(kv, "GOTELEMETRYDIR=") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "GOTELEMETRY=off", "GOTELEMETRYDIR="+dir)
}

// devRunEnv —— 子进程环境：TMPDIR 指向不可用目录时回落到系统临时根，
// 否则 `go` 在 `creating work dir` 一步失败、被误读成「代码编不过」（实测）。
func devRunEnv() ([]string, string) {
	env := devRunQuietTelemetry(os.Environ())
	td := os.Getenv("TMPDIR")
	if td != "" {
		if st, err := os.Stat(td); err == nil && st.IsDir() {
			return env, ""
		}
	}
	alt := devRunFallbackTempDir()
	if alt == "" {
		return env, ""
	}
	replaced := false
	for i, kv := range env {
		if strings.HasPrefix(kv, "TMPDIR=") {
			env[i] = "TMPDIR=" + alt
			replaced = true
		}
	}
	if !replaced {
		env = append(env, "TMPDIR="+alt)
	}
	return env, fmt.Sprintf("TMPDIR=%s 不可用 ⇒ 本次跑 go 回落系统临时根 %s（环境坏不冒充代码判决）", td, alt)
}

// devRunFallbackTempDir —— 系统临时根：先 `getconf DARWIN_USER_TEMP_DIR`（macOS 的 per-user TMPDIR），
// 再 `/tmp`、`/var/tmp`；都拿不到 ⇒ ""（调用方保持原环境、不瞎猜）。
func devRunFallbackTempDir() string {
	if out, err := exec.Command("getconf", "DARWIN_USER_TEMP_DIR").Output(); err == nil {
		if p := strings.TrimSpace(string(out)); p != "" {
			if st, serr := os.Stat(p); serr == nil && st.IsDir() {
				return p
			}
		}
	}
	for _, cand := range []string{"/tmp", "/var/tmp"} {
		if st, err := os.Stat(cand); err == nil && st.IsDir() {
			return cand
		}
	}
	return ""
}

// devRunTail —— 失败时只回「最后 20 行 + FAIL 行」：go 的报错在末尾，
// 整屏输出灌进对话既贵又淹掉判决本身。
func devRunTail(s string) string {
	var lines []string
	for _, ln := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
		if strings.TrimSpace(ln) != "" {
			lines = append(lines, ln)
		}
	}
	if len(lines) == 0 {
		return "  （go 没留输出）\n"
	}
	head := 0
	if len(lines) > 20 {
		head = len(lines) - 20
	}
	var b strings.Builder
	for _, ln := range lines[:head] {
		if strings.Contains(ln, "FAIL") {
			b.WriteString("  " + truncateDisplay(ln, 300) + "   ← FAIL 行\n")
			break
		}
	}
	for _, ln := range lines[head:] {
		b.WriteString("  " + truncateDisplay(ln, 300) + "\n")
	}
	return b.String()
}

func cmdDevRevert(inv *invocation, stdout, stderr io.Writer) int {
	// ① 位置参数检查
	if len(inv.args) > 0 {
		inv.setErr("usage", "extra_args", "多余位置参数")
		fmt.Fprintf(stderr, "%s: `dev revert` 不接受位置参数：%s\n", progName, inv.args[0])
		return exitUsage
	}
	// ② 旗标：--file / --sha 均必填
	file := inv.flagVal("--file")
	if !inv.hasFlag("--file") || file == "" {
		inv.setErr("usage", "missing_file", "缺 --file")
		fmt.Fprintf(stderr, "%s: `dev revert` 必须 --file <仓内相对>\n", progName)
		return exitUsage
	}
	sha := inv.flagVal("--sha")
	if !inv.hasFlag("--sha") || sha == "" {
		inv.setErr("usage", "missing_sha", "缺 --sha")
		fmt.Fprintf(stderr, "%s: `dev revert` 必须 --sha <16..64 位十六进制>\n", progName)
		return exitUsage
	}
	// --sha 形状：16..64 位十六进制
	if len(sha) < 16 || len(sha) > 64 {
		inv.setErr("usage", "bad_sha_len", "sha 长度须 16..64")
		fmt.Fprintf(stderr, "%s: --sha 长度须 16..64 位：%d\n", progName, len(sha))
		return exitUsage
	}
	for _, r := range sha {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			inv.setErr("usage", "bad_sha_hex", "sha 非十六进制")
			fmt.Fprintf(stderr, "%s: --sha 须为十六进制（0-9a-f）\n", progName)
			return exitUsage
		}
	}
	// ① 从 content_shas 桶读取目标内容
	prefix := sha[:2]
	blobPath := filepath.Join(stateDirOf(), "content_shas", prefix, sha)
	blob, err := os.ReadFile(blobPath)
	if err != nil {
		inv.setErr("failed", "blob_absent", "桶里没有这个 sha")
		fmt.Fprintf(stderr, "%s: 桶里没有这个 sha（%s）⇒ 退码 1\n", progName, truncateDisplay(blobPath, 120))
		return exitFail
	}
	// ② 当前件已等于该 sha ⇒ 已是该版本
	root := repoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 退码 8\n", progName)
		fmt.Fprintf(stderr, "下一步：cd <仓根> 再跑，或 export ZERG_REPO=<仓根>\n")
		return exitBlocked
	}
	targetAbs := filepath.Join(root, file)
	curSha, curOk := awSha256(targetAbs)
	if curOk && curSha == sha {
		fmt.Fprintf(stdout, "%s: %s 已是该版本（sha %s），未动\n", progName, file, sha)
		return exitOK
	}
	// ③ 恢复前先把当前内容存一份（回滚也可再回滚）
	if curOk {
		if err := fsSnapshotContent(blob); err != nil {
			inv.setErr("failed", "snapshot_fail", "存当前版本失败")
			fmt.Fprintf(stderr, "%s: 存当前版本失败：%v ⇒ 退码 1\n", progName, err)
			return exitFail
		}
	}
	// ④ 原子写回（临时件 + os.Rename）
	tmp := targetAbs + ".revert.tmp." + strconv.Itoa(os.Getpid())
	if err := os.WriteFile(tmp, blob, 0o644); err != nil {
		inv.setErr("failed", "write_tmp_fail", "写临时件失败")
		fmt.Fprintf(stderr, "%s: 写临时件失败：%v ⇒ %s 未动\n", progName, err, file)
		_ = os.Remove(tmp)
		return exitFail
	}
	if err := os.Rename(tmp, targetAbs); err != nil {
		inv.setErr("failed", "rename_fail", "落回失败")
		fmt.Fprintf(stderr, "%s: 落回失败：%v ⇒ %s 未动\n", progName, err, file)
		_ = os.Remove(tmp)
		return exitFail
	}
	// ⑤ 写回后再核一次，不等 ⇒ exitFail
	finalSha, finalOk := awSha256(targetAbs)
	if !finalOk || finalSha != sha {
		inv.setErr("failed", "verify_mismatch", "写后校验不等")
		fmt.Fprintf(stderr, "%s: 写后校验不匹配（%s ≠ %s）⇒ 退码 1\n", progName, truncateDisplay(finalSha, 24), truncateDisplay(sha, 24))
		return exitFail
	}
	fmt.Fprintf(stdout, "%s: %s 已恢复至 %s\n", progName, file, sha)
	return exitOK
}

// devCheckTimeoutRC —— `work run --test` 子进程墙钟超时退码（与 timeout(1) 的 124 同义）。
const devCheckTimeoutRC = 124

// devRunPassLine —— `work run --test` 的通过行（2026-12-07 · GAP-20261207-15）。
//
// 为什么带 `--run`：原输出只有「通过（跑了 N 个用例）」，六条不同用例的输出 sha256 逐字相同
// ⇒ 批量跑测时父代分不出**跑的是哪一条**（误传错 --run 也长得一样）。
func devRunPassLine(progName string, runCount int, runPattern string) string {
	if r := strings.TrimSpace(runPattern); r != "" {
		return fmt.Sprintf("%s: 通过（跑了 %d 个用例 · --run %s）\n", progName, runCount, r)
	}
	return fmt.Sprintf("%s: 通过（跑了 %d 个用例）\n", progName, runCount)
}
