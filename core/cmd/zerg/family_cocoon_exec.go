// family_cocoon_exec.go —— `zerg cocoon exec <id> -- <argv...>`：在运行中的茧内执行一次性命令（示例虫茧报告 P0）。
//
// 病（示例虫茧 2026-10-26 报告 · 已逐条核实）：`zerg help cocoon` 现有 10 条命令里**没有任何
// 「在运行中的茧里执行命令」的动作**；而虫族对话的工具面只剩 `zerg`（bash/read/write 已撤）⇒
// 茧里的应用（示例虫茧 CLI）**根本调不到**。底层能力早已存在：`core/internal/cocoon/backend.go`
// 的 `Exec(ctx, inst, argv, opts)` —— 缺的只是命令面。
//
// ★ 退出码口径（与示例虫茧原报告**不同**，本实现按虫族一贯口径并写清理由）：
//
//	原报告建议「子进程失败也返回 rc=0，业务码放 items[0].rc」。那正是本仓最忌讳的**假绿** ——
//	调用方（尤其模型）只看 rc 就会把失败当成功。故本命令**透传子进程退出码**（ssh / docker exec 同惯例）；
//	虫族自身的错误（茧不存在 / 未 running / 用法错 / 缺 --yes）另走 1 / 2，且信封里带 `error.code`，
//	两种失败可由「有没有 items[0]」与 `error.code` 区分。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

var cocoonExecFields = []string{"rc", "signal", "stdout", "stderr", "duration_ms", "timed_out"}

// cocoonExecWhitelist —— exec 的准入闸（P1 · 示例虫茧报告）。
//
// 口径（与虫族对话复核一致）：
//
//	① 读**现读**契约（`<meta.SpecDir>/cocoon.toml`）；读不到 ⇒ 不给结论（rc=8，读不到不当没有）。
//	② `meta.spec_sha` 非空且与现读不一致 ⇒ 拒执（契约已漂移，白名单不再作数）。
//	③ 匹配 `argv[0]` 与 `[[命令]].entry[0]`：两边都 `filepath.Clean`（**只做词法**，不解析符号链接——
//	   宿主解析会跨过沙箱边界，见 execAbsPath 的注释），然后**逐字相等**；
//	   ★ 不比 basename（同名不同路径会串）。entry 若带固定子命令（len>1），要求 argv 前几项逐字相同。
//	③′ 两边都必须是**绝对路径**：相对名由茧内 PATH 决定，白名单判不了 ⇒ 一律拒（fail-closed）。
//	④ 空白名单（老茧没写 [[命令]]）⇒ 一律拒执，错误信息里给补法，**不默认放行**。
func cocoonExecWhitelist(m *cocoon.Meta, id string, argv []string, inv *invocation, stderr io.Writer) int {
	if m == nil || strings.TrimSpace(m.SpecDir) == "" {
		inv.setErr("blocked", "spec_dir_absent", "meta 没有 schema_dir，判不了白名单")
		fmt.Fprintf(stderr, "%s: 茧 %s 的 meta 没有 SpecDir ⇒ 判不了 [[命令]] 白名单 ⇒ 退码 8（不给结论）\n", progName, id)
		return exitBlocked
	}
	specPath := filepath.Join(m.SpecDir, cocoon.SpecFileName)
	spec, err := cocoon.LoadSpec(specPath)
	if err != nil {
		inv.setErr("blocked", "spec_unreadable", err.Error())
		fmt.Fprintf(stderr, "%s: 读不到茧契约（%s）：%v ⇒ 判不了白名单 ⇒ 退码 8（不给结论）\n", progName, specPath, err)
		return exitBlocked
	}
	if lock := cocoonSpecLockOf(m); lock.State == "drift" {
		inv.setErr("blocked", "spec_drift", "契约已漂移（spec_sha 与现读不一致）")
		fmt.Fprintf(stderr, "%s: 茧 %s 的契约**已漂移**（锁 %s ⟷ 现读 %s）⇒ 白名单不再作数 ⇒ 退码 8；"+
			"先 `cocoon close` 再按新契约 `cocoon open`\n", progName, id, cocoonOrDash(lock.Locked), cocoonOrDash(lock.Current))
		return exitBlocked
	}
	want := execAbsPath(argv[0])
	if !filepath.IsAbs(argv[0]) {
		// ★ 相对 argv[0] 由茧内 PATH 决定 —— 白名单按「茧内绝对路径」写的，比不了也不该比：
		//   `echo` 在茧里可能解析到任何一处，放行等于把「哪条命令」交给 PATH。
		inv.setErr("blocked", "command_not_absolute", "argv[0] 必须是茧内绝对路径")
		fmt.Fprintf(stderr, "%s: 命令 %q 不是绝对路径 ⇒ 白名单按**茧内绝对路径**写，比不了 ⇒ 退码 2\n", progName, argv[0])
		fmt.Fprintf(stderr, "   写成契约里的那条绝对路径，例如 /bin/echo。\n")
		return exitUsage
	}
	nonAbs := 0
	for _, c := range spec.Commands {
		if len(c.Entry) == 0 {
			continue
		}
		if !filepath.IsAbs(c.Entry[0]) {
			nonAbs++
			continue
		}
		if execAbsPath(c.Entry[0]) != want {
			continue
		}
		if len(c.Entry) > 1 {
			if len(argv) < len(c.Entry) {
				continue
			}
			match := true
			for i := 1; i < len(c.Entry); i++ {
				if argv[i] != c.Entry[i] {
					match = false
					break
				}
			}
			if !match {
				continue
			}
		}
		return exitOK
	}
	inv.setErr("blocked", "command_not_whitelisted", "argv[0] 不在 [[命令]] 白名单")
	fmt.Fprintf(stderr, "%s: 命令 %q 不在茧 %s 的 [[命令]] 白名单里。\n", progName, argv[0], id)
	if nonAbs > 0 {
		fmt.Fprintf(stderr, "   ★ 有 %d 条 [[命令]] 的 entry[0] 不是**茧内绝对路径**（如 %q）⇒ 按口径一律不匹配；\n"+
			"   白名单要写成 /bin/echo 这种绝对路径（相对名由茧内 PATH 决定，语义不可判）。\n", nonAbs, spec.Commands[0].Entry[0])
	}
	if len(spec.Commands) == 0 {
		fmt.Fprintf(stderr, "   该茧契约**没有 [[命令]] 段**（老茧）⇒ 一律拒执、不默认放行。\n"+
			"   补法：在 cocoon.toml 里加 [[命令]] name/entry，再 `cocoon close` + `cocoon open`。\n")
	} else {
		names := make([]string, 0, len(spec.Commands))
		for _, c := range spec.Commands {
			names = append(names, fmt.Sprintf("%s=%v", c.Name, c.Entry))
		}
		fmt.Fprintf(stderr, "   已声明：%s\n", strings.Join(names, " · "))
	}
	return exitUsage
}

// execAbsPath —— 锚定口径：**只做词法**（Clean），**不解析符号链接**。
//
//	★ 为什么删掉 EvalSymlinks（P3 · 3e 现读发现的真绕过）：白名单比的是**茧内**路径，
//	  而 `EvalSymlinks` 解析的是**宿主**文件系统 —— 两者不是一棵树。宿主 /tmp/x → /bin/echo
//	  时，`argv[0] = /tmp/x` 会被洗成白名单里的 /bin/echo 而放行；茧内 /tmp/x 完全可以是
//	  另一个程序。解析一次就跨过了沙箱边界，白名单随之失效。
//	  词法比较是 fail-closed：`/bin/./echo` 仍等于 `/bin/echo`，而「同一个文件的另一条路径」
//	  必须由契约自己列出（宁可拒，不可猜）。
func execAbsPath(p string) string {
	return filepath.Clean(p)
}

// cocoonExecWallclockSlack —— exec 的 CLI 墙钟相对后端超时的宽限（见 wallclockDeadline）。
//
// 2s 够后端把「到期 → SIGTERM → 收尸 → 回 124」走完；后端自己卡死（忽略 SIGTERM、要等它自己的
// 10s 宽限再 SIGKILL）时，墙钟仍会在 d+2s 兜底退 11 —— 那一档本来就写明「万不得已」。
const cocoonExecWallclockSlack = 2 * time.Second

// cocoonExecEnv —— exec 的环境面：与「起服务」（orchestrate.launch）**同源**，不另拼一份。
//
//	① 契约 `[环境]`：`cocoon.ExecEnvFor` 与 launch 同一份合并口径（`Spec.Env` ＋ specEnvDefaults
//	   的 TZ/LANG 作底，AI 三件同名覆盖）。为什么必须由命令面带上：跨进程 exec 取回实例时后端
//	   手里没有 spec 快照（execView 给 nil），后端自己只拼得出 PATH —— 实测 `exec -- env` 只有 PATH。
//	② AI 三件：调 open 用的**同一个** `cocoonAIInject`（SkipLive 档 ⇒ exec 不拨号），`plan.Env`
//	   就是起服务时塞进 `OrchestrateOpts.AIEnv` 的那一份（ZERG_AI_BASE / MODEL / TOKEN_FILE /
//	   SOCKET）。这里不重算 base、不重拼缺省 —— 两处各写一份正是 T4 的老病。
//	③ HOME：后端档只给 PATH，缺 HOME 时 `~` 解析为空、`zerg ai chat` 之类找不到自己的配置面；
//	   契约显式写了 HOME 就以契约为准（不覆盖）。换根档给 /root（宿主的家不在茧内）。
//
// 缺件一律**明告不静默**：读不到契约 / 算不出 AI 形状 / 令牌件不在盘上 ⇒ 各给一句 stderr。
func cocoonExecEnv(cdir, id string, m *cocoon.Meta, stderr io.Writer) map[string]string {
	spec, why := cocoonSpecOfMeta(m)
	if spec == nil {
		fmt.Fprintf(stderr, "%s: exec 环境：%s ⇒ 本次只注入 HOME（茧内拿不到 [环境] 与 AI 三件；不是静默跳过）\n", progName, why)
	}
	aiEnv := map[string]string{}
	if spec != nil && spec.Cocoon.AI.Enabled {
		tokenHost := cocoon.AITokenHostPath(cdir)
		plan, _, adv, err := cocoonAIInject(id, tokenHost, spec, false)
		if err != nil {
			fmt.Fprintf(stderr, "%s: exec 环境：AI 三件算不出来（%v）⇒ 本次**不注入** ZERG_AI_*（茧内调不到 broker）\n", progName, err)
		} else {
			aiEnv = plan.Env
			for _, a := range adv {
				fmt.Fprintf(stderr, "%s: exec 环境：%s\n", progName, a)
			}
			if _, serr := os.Stat(tokenHost); serr != nil {
				fmt.Fprintf(stderr, "%s: exec 环境：令牌件 %s 读不到（%v）⇒ ZERG_AI_TOKEN_FILE 指向虚空，茧内 `zerg ai chat` 会报读不到令牌；先 `cocoon close` ＋ `cocoon open` 重落\n", progName, tokenHost, serr)
			}
		}
	}
	env := cocoon.ExecEnvFor(spec, aiEnv)
	if env == nil {
		env = map[string]string{}
	}
	if _, ok := env["HOME"]; !ok {
		home := strings.TrimSpace(os.Getenv("HOME"))
		if cocoon.CocoonChroots(spec) {
			home = "/root"
		}
		if home != "" {
			env["HOME"] = home
		}
	}
	return env
}

// cmdCocoonExec —— `zerg cocoon exec <id> [--timeout <dur>] [--dir <茧内路径>] [--stdin-json <串>]
//
//	[--json <字段>] -- <argv...>`（危险档 D3：茧内任意命令 ⇒ 必须 --yes）
func cmdCocoonExec(inv *invocation, stdout, stderr io.Writer) int {
	tail := inv.orig
	if len(inv.path) <= len(inv.orig) {
		tail = inv.orig[len(inv.path):]
	}

	id := ""
	yes := inv.yes
	timeout := 60 * time.Second
	dir := ""
	var stdinBytes []byte
	var argv []string

	// 取「--」之后的原样 argv：`--` 之前只认本命令的旗标与一个茧 id。
	for i := 0; i < len(tail); i++ {
		a := tail[i]
		if a == "--" {
			argv = append([]string{}, tail[i+1:]...)
			break
		}
		name, val, hasVal := a, "", false
		if k := strings.Index(a, "="); k >= 0 {
			name, val, hasVal = a[:k], a[k+1:], true
		}
		switch name {
		case "--timeout":
			if !hasVal {
				if i+1 >= len(tail) {
					fmt.Fprintf(stderr, "%s: `--timeout` 缺值\n", progName)
					return exitUsage
				}
				i++
				val = tail[i]
			}
			d, err := time.ParseDuration(val)
			if err != nil || d <= 0 {
				fmt.Fprintf(stderr, "%s: `--timeout` 认不出（%q）⇒ 退码 2\n", progName, val)
				return exitUsage
			}
			timeout = d
		case "--dir":
			if !hasVal {
				if i+1 >= len(tail) {
					fmt.Fprintf(stderr, "%s: `--dir` 缺值\n", progName)
					return exitUsage
				}
				i++
				val = tail[i]
			}
			dir = val
		case "--stdin-json":
			if !hasVal {
				if i+1 >= len(tail) {
					fmt.Fprintf(stderr, "%s: `--stdin-json` 缺值\n", progName)
					return exitUsage
				}
				i++
				val = tail[i]
			}
			stdinBytes = []byte(val)
		case "--yes":
			yes = true
		case "--json":
			// 全局面消费；值必须一并跳过（否则字段表会被当成位置参数）
			if !hasVal && i+1 < len(tail) {
				i++
			}
		default:
			if strings.HasPrefix(a, "-") {
				fmt.Fprintf(stderr, "✗ 未知参数: %s\n", a)
				return exitUsage
			}
			if id != "" {
				fmt.Fprintf(stderr, "%s: `cocoon exec` 只收一个茧 id（又给了 %q）⇒ 退码 2\n", progName, a)
				return exitUsage
			}
			id = a
		}
	}

	if id == "" || len(argv) == 0 {
		fmt.Fprintf(stderr, "用法：%s cocoon exec <id> [--timeout <时长>] [--dir <茧内路径>] [--stdin-json <串>] -- <命令> [参数…]\n", progName)
		fmt.Fprintf(stderr, "%s: 要茧 id ＋ `--` 之后的命令（缺一不可）⇒ 退码 2\n", progName)
		return exitUsage
	}
	if !cocoonValidID(id) {
		inv.setErr("usage", "bad_cocoon_id", "茧 id 非法")
		fmt.Fprintf(stderr, "%s: 茧 id %q 非法（不许 . / .. / 路径分隔符）⇒ 退码 2\n", progName, id)
		return exitUsage
	}
	// 危险档：茧内任意命令 ⇒ 必须 --yes（与全仓写面同口径）。
	// ★ 走全仓统一的 writeGuardYes（写盘点判据要求：登记 gated_by=[--yes] 就必须真调它）。
	if rc := writeGuardYes(inv, stderr); rc != exitOK {
		return rc
	}
	// `--dry-run` 对 exec 无意义（干跑也解释不出「将要执行什么」的副作用面）⇒ 明拒，不静默真跑。
	if inv.dryRun {
		fmt.Fprintf(stderr, "%s: `cocoon exec` 不支持 --dry-run（要么真跑，要么不跑）⇒ 退码 2\n", progName)
		return exitUsage
	}
	if !yes && !inv.yes {
		inv.setErr("blocked", "need_yes", "危险档：茧内执行任意命令需 --yes")
		fmt.Fprintf(stderr, "%s: `cocoon exec` 是**危险档**（茧内任意命令）⇒ 需 --yes\n", progName)
		return exitUsage
	}

	cdir := cocoonMetaDir(id)
	m, err := cocoonReadMeta(cocoon.MetaPath(cdir))
	if err != nil {
		if errors.Is(err, cocoon.ErrNotFound) {
			inv.setErr("failed", "cocoon_not_found", "meta 不存在")
			fmt.Fprintf(stderr, "%s: 茧 %s 不存在（%s 读不到）⇒ 退码 1\n", progName, id, cocoon.MetaPath(cdir))
			return exitFail
		}
		inv.setErr("failed", "meta_read_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 读 meta 失败：%v ⇒ 退码 1\n", progName, err)
		return exitFail
	}
	if m.Phase != cocoon.PhaseRunning {
		inv.setErr("failed", "cocoon_not_running", "茧不在 running")
		fmt.Fprintf(stderr, "%s: 茧 %s 现读 phase=%q（不是 running）⇒ 退码 1\n", progName, id, m.Phase)
		return exitFail
	}

	// [[命令]] 白名单（P1）：在**命令层**现读契约判定 —— 后端手里只有 Provision 那刻的 spec 快照，
	// 同样过时；要「当前 spec」只能从 meta.SpecDir 现读。先判漂移（spec_sha），再过白名单。
	if rc := cocoonExecWhitelist(m, id, argv, inv, stderr); rc != exitOK {
		return rc
	}
	// 环境面（2026-11-05 缝）：契约 `[环境]` ＋ AI 三件 ＋ HOME —— 与「起服务」同一份口径
	// （见 cocoon.ExecEnvFor / cocoonExecEnv 的注释）。白名单没过就不谈注入：先拒执再谈环境。
	execEnv := cocoonExecEnv(cdir, id, m, stderr)

	backendName := m.Backend
	if backendName == "" {
		backendName = cocoonBackendName()
	}
	be, err := cocoonBackendFactory(backendName)
	if err != nil {
		inv.setErr("failed", "backend_unavailable", err.Error())
		fmt.Fprintf(stderr, "%s: 取后端 %q 失败：%v ⇒ 退码 1\n", progName, backendName, err)
		return exitFail
	}
	// ★ 茧目录也交给后端（与 open / close 两处对称）：假后端的实例表落在茧目录里，
	//   不接线 ⇒ 它只会在**本进程内存**里查，而这条命令的每一次调用都是独立进程。
	//   这里读到的是**已存在**的茧目录（上面刚读过 meta），不会因「目录不在」而误红。
	if werr := cocoonWireCocoonDir(be, cdir); werr != nil {
		inv.setErr("failed", "backend_unavailable", werr.Error())
		fmt.Fprintf(stderr, "%s: 后端不接受茧目录 %s：%v ⇒ 退码 1（未执行）\n", progName, cdir, werr)
		return exitFail
	}
	inst := cocoon.Instance{ID: id, Backend: backendName, Root: cdir, PID: m.PID}
	if m.BackendInstance != "" {
		inst.ID = m.BackendInstance
	}

	ctx := context.Background()
	res, err := be.Exec(ctx, inst, argv, cocoon.ExecOpts{Timeout: timeout, Stdin: stdinBytes, Dir: dir, Env: execEnv})
	if err != nil {
		inv.setErr("failed", "exec_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 茧内执行失败：%v ⇒ 退码 1\n", progName, err)
		return exitFail
	}

	so, se := string(res.Stdout), string(res.Stderr)
	if inv.jsonGiven {
		payload := map[string]any{
			"schema": "zerg/v1", "kind": "CocoonExec",
			"items": []map[string]any{{
				"rc": res.RC, "signal": res.Signal, "stdout": so, "stderr": se,
				"duration_ms": res.MS, "timed_out": res.TimedOut,
			}},
			"meta":     map[string]any{"cocoon": id, "argv": argv, "source": "cocoon://" + id},
			"warnings": []string{}, "truncated": false,
		}
		b, _ := json.Marshal(payload)
		fmt.Fprintln(stdout, string(b))
	} else {
		fmt.Fprintf(stdout, "%s: 茧 %s · rc=%d · %d ms%s\n", progName, id, res.RC, res.MS, map[bool]string{true: "（超时）", false: ""}[res.TimedOut])
		if so != "" {
			fmt.Fprint(stdout, so)
			if !strings.HasSuffix(so, "\n") {
				fmt.Fprintln(stdout)
			}
		}
		if se != "" {
			fmt.Fprint(stderr, se)
			if !strings.HasSuffix(se, "\n") {
				fmt.Fprintln(stderr)
			}
		}
	}
	// ★ 透传子进程退出码（0–255）；超时由后端按 timeout(1) 口径给 124 —— CLI 墙钟为此比
	// `--timeout` 晚 cocoonExecWallclockSlack 到点（见 wallclockDeadline），让这条 124 先落地。
	if res.RC < 0 || res.RC > 255 {
		return exitFail
	}
	return res.RC
}
