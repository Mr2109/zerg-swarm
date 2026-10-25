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
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

var cocoonExecFields = []string{"rc", "signal", "stdout", "stderr", "duration_ms", "timed_out"}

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
	inst := cocoon.Instance{ID: id, Backend: backendName, Root: cdir, PID: m.PID}
	if m.BackendInstance != "" {
		inst.ID = m.BackendInstance
	}

	ctx := context.Background()
	res, err := be.Exec(ctx, inst, argv, cocoon.ExecOpts{Timeout: timeout, Stdin: stdinBytes, Dir: dir})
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
	// ★ 透传子进程退出码（0–255）；超时由后端按 timeout(1) 口径给 124。
	if res.RC < 0 || res.RC > 255 {
		return exitFail
	}
	return res.RC
}
