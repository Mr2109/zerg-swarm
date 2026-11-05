// family_egg_logs.go —— `zerg egg logs`（承接 `Q-192` · 卵日志面进命令树 · 只读）。
//
// 病（承接口径逐字）：卵的日志面**不在命令树上** —— 今天取一枚卵在某台机上的日志只能
// 人肉 `ssh <机> 'ls -la ~/agent/*.log'`。本命令把它接上**既有**主控查询面（✗ 不新开一条路）：
//
//	zerg egg logs <卵 id> [--machine <机>] [--tail <N>] [--json <字段>]
//
//	<卵 id>    `<模型 id>@<主机>`（照 `zerg egg ls` / `egg show` 的 `egg_id` 那一格）
//	--machine  要查的那台机（可省：缺省取卵 id 里 `@` 后面那台）
//	--tail N   只看最后 N 行（可省：缺省全给；给了就必须是正整数）
//	--json     机器面（字段表 = eggLogsFields，与命令树 `fields` 同一份）
//
// 数据源（两跳，都是**既有**端点）：
//
//	① `GET /api/fleet/models`                    —— 名册：判「这台机在不在册」
//	② `GET /api/fleet/logs/query?machine=<机>`   —— 该机的日志行（`zerg agent logs` 用的同一口）
//
// 归属口径（★ 本命令**唯一**的筛选规则，写死在这里，✗ 不猜）：
//
//	只取 `model` 格 == 这枚卵的模型 id 的行 —— 一行没点名这个模型 ⇒ 它不属这枚卵。
//	同一台机上的其余行（`model` 空 / 是别的模型）不归这枚卵；要看整机日志走 `zerg agent logs <机>`。
//
// 退码（真源 = `exitcodes.go` 的表，本件不写死数字）：
//
//	0  出了日志（含「这枚卵在这台机上一行都没有」= **空结论**，stderr 明写，✗ 不当取不到）
//	2  用法错：缺卵 id / 多给位置参数 / 卵 id 既无 `@主机` 又没给 `--machine` / `--tail` 不是正整数
//	8  不给结论：机器不在名册（`machine_not_found`）· 名册或日志面取不到（kind 照 `fetchInv` 分类）
//
// 只读：不建目录、不写件、不写审计、不落缓存；两个请求都是 GET。
package main

import (
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
)

// eggLogsFields —— `--json` 的字段闭集（命令树 `fields` 与 `help export` 都读这一份）。
//
// 行形状逐字照主控日志面的行（`/api/fleet/logs/query` 的每个元素）：
// `ts` / `level` / `machine` / `component` / `model` / `request_id` / `message`。
var eggLogsFields = []string{"ts", "level", "machine", "component", "model", "request_id", "message"}

// eggLogsDisplay —— 人面/行式面渲染的五格（机器面仍是全集，✗ 不因 TTY 改形状）。
var eggLogsDisplay = []string{"ts", "level", "component", "model", "message"}

func cmdEggLogs(inv *invocation, stdout, stderr io.Writer) int {
	// ── 位置参数：一个卵 id ────────────────────────────────────────────────
	if len(inv.args) == 0 {
		inv.setErr("usage", "missing_egg_id", "缺卵 id")
		fmt.Fprintf(stderr, "%s: `egg logs` 要一个卵 id（`<模型 id>@<主机>`，照 `zerg egg ls` 的 egg_id 那一格）\n", progName)
		fmt.Fprintf(stderr, "用法: zerg egg logs <卵 id> [--machine <机>] [--tail <N>] [--json <字段>]\n")
		return exitUsage
	}
	if len(inv.args) > 1 {
		inv.setErr("usage", "too_many_args", "只收一个卵 id")
		fmt.Fprintf(stderr, "%s: `egg logs` 只收**一个**卵 id（多给的是 %q）\n", progName, inv.args[1])
		return exitUsage
	}

	eggID := strings.TrimSpace(inv.args[0])
	model, host := eggID, ""
	if k := strings.LastIndex(eggID, "@"); k > 0 && k < len(eggID)-1 {
		model, host = strings.TrimSpace(eggID[:k]), strings.TrimSpace(eggID[k+1:])
	}
	if model == "" {
		inv.setErr("usage", "empty_egg_id", "卵 id 是空串")
		fmt.Fprintf(stderr, "%s: `egg logs` 的卵 id 是空串\n", progName)
		return exitUsage
	}

	machine := inv.flagVal("--machine")
	if machine == "" {
		machine = host
	}
	if machine == "" {
		inv.setErr("usage", "missing_machine", "卵 id 里没有 @主机，也没给 --machine")
		fmt.Fprintf(stderr, "%s: 卵 id %q 里没有 `@主机`，也没给 `--machine` ⇒ 不知道查哪台机（退码 2）\n", progName, eggID)
		fmt.Fprintf(stderr, "用法: zerg egg logs <模型 id>@<主机> | zerg egg logs <模型 id> --machine <主机>\n")
		return exitUsage
	}

	tail := 0
	if raw := inv.flagVal("--tail"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 {
			inv.setErr("usage", "bad_tail", "`--tail` 不是正整数")
			fmt.Fprintf(stderr, "%s: `--tail` 要一个**正整数**（现得 %q）；不看上限就不给这个旗标\n", progName, raw)
			return exitUsage
		}
		tail = v
	}

	c := newClient()

	// ── ① 名册：判机器在不在册（✗ 不拿「日志面空集」当「机器不存在」）──────
	var fleet jsonObj
	if rc := fetchInv(inv, c, "/api/fleet/models", &fleet, stderr); rc != exitOK {
		return rc
	}
	known := false
	for _, it := range asList(fleet["models"]) {
		o := asObj(it)
		if o == nil {
			continue
		}
		if strings.TrimSpace(cell(o["host"])) == machine {
			known = true
			break
		}
	}
	if !known {
		inv.setErr("blocked", "machine_not_found", "机器不在卵名册里："+machine)
		fmt.Fprintf(stderr, "%s: 机器 %q **不在卵名册**（`GET /api/fleet/models` 里没有这个 host）⇒ 不给结论（退码 8）\n", progName, machine)
		fmt.Fprintf(stderr, "下一步：`zerg egg ls` 看现役卵与它们的 host —— 本命令只查名册点过名的机\n")
		return exitBlocked
	}

	// ── ② 该机日志面 ──────────────────────────────────────────────────────
	var payload []jsonObj
	if rc := fetchInv(inv, c, "/api/fleet/logs/query?machine="+url.QueryEscape(machine), &payload, stderr); rc != exitOK {
		return rc
	}

	rows := make([]map[string]string, 0, len(payload))
	for _, o := range payload {
		if strings.TrimSpace(cell(o["model"])) != model {
			continue
		}
		rows = append(rows, project(o, eggLogsFields))
	}
	if tail > 0 && len(rows) > tail {
		rows = rows[len(rows)-tail:]
	}

	if len(rows) == 0 {
		fmt.Fprintf(stderr, "%s: %s 这台机的日志面里**没有点名 %q 的行** —— 这是**空结论**（退码 0），不是取不到\n", progName, machine, model)
	} else {
		fmt.Fprintf(stderr, "%s: egg logs %s · 命中 %d 行（只取 `model`=%q 的行 · 源 GET /api/fleet/logs/query）\n", progName, eggID, len(rows), model)
	}
	return listCmd(inv, stdout, stderr, eggLogsDisplay, rows)
}
