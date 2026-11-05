// family_dev_selftest.go —— `zerg dev build` / `zerg dev test` 的**自验档**（缺口 GAP-20261101-09 · P2）。
//
// 缺口逐字：「没有 `zerg dev build` / `zerg dev test` ⇒ 对话改完代码无法自己验证，只能让父代跑
// go build，闭环断在验收」。修法：两个既有动作各补一条**无候选**的默认档 —— 不改命令名、
// 不动候选区那一档（判据先于自动化那三条一格不松）：
//
//	zerg dev build [--pkg <包>] [--outdir <目录>] [--json <字段>]
//	zerg dev test  [--pkg <包>] [--run <正则>] [--json <字段>]
//
// 三条口径：
//
//	① **制品不进仓**：缺省产物落系统临时目录下的 `zerg-dev-build-*`（`-o <临时目录>/`）；
//	   `--outdir` 指到**仓内**就变成写工作树的危险面 ⇒ 必须 `--yes`（缺 ⇒ 退 2 · 一个字节不写）。
//	② **判决不另立**：build 的判决 = `go build` 的退码；test 的判决走既有 `dev test --pkg` 那一支
//	   （`cmdDevTestScoped`：逐包日志 + 红时贴原文），✗ 不新造第二套「算不算过」。
//	③ **不猜目标**：包名先归一化（`core/…` / `./…` 都收），绝对路径 / `..` / 空包 ⇒ 退 2；
//	   位置参数一律不收（`dev build x` 仍是用法错 —— 矩阵里那格 `dev/build#缺 --yes（D2）` 不动）。
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// devSelfBuildTempPrefix —— 缺省产物落点的临时目录前缀（函数返回**不删**：编出来的件要能复用；
// 目录在系统临时根下、不在仓内 ⇒ 下一次由系统回收）。
const devSelfBuildTempPrefix = "zerg-dev-build-"

// 自验档的 `--json` 字段表（`dev test` 复用作用域档那张：step/verdict/rc/log_path）。
var devBuildFields = []string{"step", "verdict", "rc", "artifact_dir"}
var devDevTestSelfFields = []string{"step", "verdict", "rc", "log_path"}

// devSelfPkgDefault —— 缺省目标：核心模块整棵（`./...`，以 `core/` 为 cwd）。
const devSelfPkgDefault = "./..."

// devSelfPkg —— 把 `--pkg` 归一化成**相对 core 模块根**的包形态。
//
// 收的形状：空（⇒ `./...`）· `./x` / `x` / `core/x` / `core`（⇒ 去掉 `core/` 前缀）；
// 不收：绝对路径 / 含 `..` 段 / 含空白的串（照 `dev check --test` 的同一条「不猜」纪律）。
func devSelfPkg(inv *invocation) (string, string) {
	raw := strings.TrimSpace(inv.flagVal("--pkg"))
	if raw == "" {
		return devSelfPkgDefault, ""
	}
	if filepath.IsAbs(raw) || strings.HasPrefix(raw, "/") {
		return "", fmt.Sprintf("包 %q 是绝对路径 —— 只收相对 `core/` 模块根的包（例：core/cmd/zerg）", raw)
	}
	norm := filepath.ToSlash(raw)
	if norm == "core" {
		norm = "."
	} else if strings.HasPrefix(norm, "core/") {
		norm = strings.TrimPrefix(norm, "core/")
	}
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return "", fmt.Sprintf("包 %q 含 `..` —— 出不了 core 模块根（不猜目标）", raw)
		}
	}
	if strings.ContainsAny(norm, " \t") {
		return "", fmt.Sprintf("包 %q 含空白 —— 不是一个包名", raw)
	}
	if !strings.HasPrefix(norm, "./") && norm != "." {
		norm = "./" + norm
	}
	return norm, ""
}

// devSelfInsideRepo —— abs 是否落在仓根内（含相等）。
func devSelfInsideRepo(root, abs string) bool {
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}

// cmdDevBuildLocal —— `zerg dev build`（无 `--candidate`）：只编，产物落临时目录。
//
// 退码：0 编过 / 1 编不过（附最后 20 行原文）/ 2 用法错（位置参数 · 包形态 · 仓内 --outdir 缺 --yes）/
// 8 给不了结论（仓根 / core 模块 / go 缺失 · 超时）——「跑不起来」不许冒充「编不过」。
func cmdDevBuildLocal(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) > 0 {
		inv.setErr("usage", "unexpected_positional", "dev build 不收位置参数")
		fmt.Fprintf(stderr, "%s: `dev build` 不收位置参数（多给了 %q）—— 目标走 `--pkg`，候选走 `--candidate`\n", progName, inv.args[0])
		return exitUsage
	}
	pkg, why := devSelfPkg(inv)
	if why != "" {
		inv.setErr("usage", "bad_pkg", why)
		fmt.Fprintf(stderr, "%s: %s ⇒ 退码 2\n", progName, why)
		return exitUsage
	}
	root := repoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 不给结论（退码 %d）\n", progName, exitBlocked)
		return exitBlocked
	}
	coreDir := filepath.Join(root, "core")
	if st, err := os.Stat(filepath.Join(coreDir, "go.mod")); err != nil || st.IsDir() {
		inv.setErr("blocked", "core_module_absent", "core/ 模块不在盘上")
		fmt.Fprintf(stderr, "%s: core/go.mod 不在盘上（%s）⇒ 不给结论（退码 %d · 不猜）\n", progName, coreDir, exitBlocked)
		return exitBlocked
	}
	if _, err := exec.LookPath("go"); err != nil {
		inv.setErr("blocked", "go_absent", "本机没有 go")
		fmt.Fprintf(stderr, "%s: 本机没有 `go` ⇒ 编不了（不给结论 · 退码 %d）\n", progName, exitBlocked)
		return exitBlocked
	}

	// `--dry-run`：干跑只出计划（零 exec · 零写盘 · 连临时目录都不建）—— 照危险档同一条口径。
	if inv.dryRun {
		plan := fmt.Sprintf("cd %s && go build -mod=mod -o <临时目录>/ %s", coreDir, pkg)
		fmt.Fprintf(stderr, "%s: [dry-run] 将运行：%s（零执行 · 零写盘）\n", progName, plan)
		rows := []map[string]string{
			{"step": plan, "verdict": "PLAN", "rc": "0", "artifact_dir": ""},
		}
		if r := listCmd(inv, stdout, stderr, []string{"step", "verdict", "rc", "artifact_dir"}, rows); r != exitOK {
			return r
		}
		return exitOK
	}

	// ---- 产物落点：缺省临时目录；`--outdir` 落仓内 ⇒ 危险写面，必须 `--yes` ----
	outdir, transient, rc := devSelfBuildOutdir(inv, root, stderr)
	if rc != exitOK {
		return rc
	}
	args := []string{"build", "-mod=mod", "-o", outdir + string(os.PathSeparator), pkg}

	env, tmpNote := devRunEnv()
	if tmpNote != "" {
		fmt.Fprintf(stderr, "%s: %s\n", progName, tmpNote)
	}
	ctx, cancel := context.WithTimeout(context.Background(), devCheckTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = coreDir
	cmd.Env = env
	var eb strings.Builder
	cmd.Stdout, cmd.Stderr = &eb, &eb
	start := time.Now()
	runErr := cmd.Run()
	raw := eb.String()

	if ctx.Err() == context.DeadlineExceeded {
		inv.setErr("blocked", "build_timeout", "编译超时")
		fmt.Fprintf(stderr, "%s: 编译超时（%s）—— 不给结论（退码 %d）\n", progName, devCheckTimeout, exitBlocked)
		return exitBlocked
	}
	code := devSelfExitCode(runErr)
	// `-o <目录>/` 只对**可执行包**成立：目标全是库包时 Go 会以 "no main packages to build" 退 1，
	// 那不是编不过、是「这个包本来就没有制品」。⇒ 退回来只过编译（`go build <pkg>`，不产件），
	// 判决仍是**同一个退出码**；artifact_dir 落空串（「没有制品」≠「制品在哪」）。
	libOnly := code != 0 && strings.Contains(raw, "no main packages to build")
	if libOnly {
		args = []string{"build", "-mod=mod", pkg}
		ctx2, cancel2 := context.WithTimeout(context.Background(), devCheckTimeout)
		defer cancel2()
		cmd = exec.CommandContext(ctx2, "go", args...)
		cmd.Dir = coreDir
		cmd.Env = env
		eb.Reset()
		cmd.Stdout, cmd.Stderr = &eb, &eb
		runErr = cmd.Run()
		raw = eb.String()
		if ctx2.Err() == context.DeadlineExceeded {
			inv.setErr("blocked", "build_timeout", "编译超时")
			fmt.Fprintf(stderr, "%s: 编译超时（%s）—— 不给结论（退码 %d）\n", progName, devCheckTimeout, exitBlocked)
			return exitBlocked
		}
		code = devSelfExitCode(runErr)
	}
	if code < 0 {
		inv.setErr("blocked", "go_not_startable", "起不了 go")
		fmt.Fprintf(stderr, "%s: 起不了 `go`：%v —— 不给结论（退码 %d）\n", progName, runErr, exitBlocked)
		return exitBlocked
	}
	verdict := "PASS"
	if code != 0 {
		verdict = "FAIL"
	}
	artifact := outdir
	if libOnly {
		artifact = ""
	}
	step := fmt.Sprintf("core: go %s", strings.Join(args, " "))
	if verdict == "FAIL" {
		fmt.Fprintf(stderr, "%s: 编译不过 —— 退码 %d\n%s", progName, code, devRunTail(raw))
	} else {
		if libOnly {
			fmt.Fprintf(stderr, "%s: 编译通过 —— %s（%.1fs · 库包只过编译，无制品）\n", progName, pkg, time.Since(start).Seconds())
		} else {
			fmt.Fprintf(stderr, "%s: 编译通过 —— %s（%.1fs · 制品在 %s%s）\n", progName, pkg,
				time.Since(start).Seconds(), outdir, devSelfBuildWhere(transient))
		}
	}
	rows := []map[string]string{
		{"step": step, "verdict": verdict, "rc": strconv.Itoa(code), "artifact_dir": artifact},
	}
	if r := listCmd(inv, stdout, stderr, []string{"step", "verdict", "rc", "artifact_dir"}, rows); r != exitOK {
		return r
	}
	if code != 0 {
		return exitFail
	}
	return exitOK
}

// devSelfBuildOutdir —— 产物落点：缺省建临时目录；`--outdir` 落仓内要 `--yes`。
func devSelfBuildOutdir(inv *invocation, root string, stderr io.Writer) (dir string, transient bool, rc int) {
	raw := strings.TrimSpace(inv.flagVal("--outdir"))
	if raw == "" {
		d, err := os.MkdirTemp("", devSelfBuildTempPrefix)
		if err != nil {
			inv.setErr("blocked", "tmpdir_failed", err.Error())
			fmt.Fprintf(stderr, "%s: 建不了临时产物目录（%v）⇒ 不给结论（退码 %d）\n", progName, err, exitBlocked)
			return "", false, exitBlocked
		}
		return d, true, exitOK
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		inv.setErr("usage", "bad_outdir", err.Error())
		fmt.Fprintf(stderr, "%s: `--outdir %q` 解析不了绝对路径：%v ⇒ 退码 2\n", progName, raw, err)
		return "", false, exitUsage
	}
	if devSelfInsideRepo(root, abs) && !inv.yes {
		// 写工作树 = 危险写面：`--yes` 是唯一的门（✗ 不静默写仓、✗ 改成 /dev/null 糊过去）。
		inv.setErr("usage", "outdir_in_repo_without_yes", "仓内 --outdir 要 --yes")
		fmt.Fprintf(stderr, "%s: `--outdir %s` 落在仓内（工作树）⇒ 危险写面，必须 `--yes`（缺 ⇒ 退码 2 · 一个字节不写）\n", progName, abs)
		fmt.Fprintf(stderr, "%s: 不想写仓就去掉 `--outdir`（缺省产物落系统临时目录）\n", progName)
		return "", false, exitUsage
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		inv.setErr("failed", "outdir_create_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 建不了产物目录 %s（%v）\n", progName, abs, err)
		return "", false, exitFail
	}
	return abs, false, exitOK
}

// devSelfBuildWhere —— 产物落点的口径注（临时目录 vs 人给的目录）。
func devSelfBuildWhere(transient bool) string {
	if transient {
		return " · 系统临时目录 · 不进仓"
	}
	return ""
}

// devSelfExitCode —— 子进程退码：没起得来 ⇒ -1（调用方按「不给结论」判，✗ 不冒充编不过）。
func devSelfExitCode(err error) int {
	if err == nil {
		return 0
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode()
	}
	return -1
}

// cmdDevTestLocal —— `zerg dev test`（无 `--candidate` / 无 `--pkg` / 无 `--run`）：只测。
//
// 缺省目标 = core 整模块（`--pkg core` ⇒ `go test ./... -count=1`）；判决与输出完全走既有
// `cmdDevTestScoped`（逐条日志 + 红时贴原文 · 退码 0/1/2/8 一字不动）——「只测」只是给
// 缺省目标，不是第二套测试口径。
func cmdDevTestLocal(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) > 0 {
		inv.setErr("usage", "unexpected_positional", "dev test 不收位置参数")
		fmt.Fprintf(stderr, "%s: `dev test` 不收位置参数（多给了 %q）—— 目标走 `--pkg`\n", progName, inv.args[0])
		return exitUsage
	}
	kv := map[string][]string{}
	for k, v := range inv.kv {
		kv[k] = v
	}
	if inv.dryRun {
		plan := fmt.Sprintf("cd %s && go test ./... -count=1", filepath.Join(repoRoot(), "core"))
		fmt.Fprintf(stderr, "%s: [dry-run] 将运行：%s（零执行）\n", progName, plan)
		rows := []map[string]string{{"step": plan, "verdict": "PLAN", "rc": "0", "log_path": ""}}
		if r := listCmd(inv, stdout, stderr, []string{"step", "verdict", "rc", "log_path"}, rows); r != exitOK {
			return r
		}
		return exitOK
	}
	kv["--pkg"] = []string{"core"}
	inv.kv = kv
	fmt.Fprintf(stderr, "%s: 没给 `--pkg` ⇒ 按整模块跑（core ./...）；要收窄用 `--pkg core/<包>` [--run <正则>]\n", progName)
	return cmdDevTestScoped(inv, stdout, stderr)
}
