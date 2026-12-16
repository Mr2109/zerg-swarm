package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// 设备模型锁的命令面（设计-设备模型锁定-v0.5 · 批次 5）。
//
// 三条命令都只是 `/api/fleet/lock`、`/api/fleet/locks` 的前门：
// 主控内存/锁表是唯一真相，CLI 不自己写盘（与 task priority / set-model 同一条写路径）。

func routeLockTTLPart(inv *invocation) string {
	ttl := strings.TrimSpace(inv.flagVal("--ttl"))
	if ttl == "" {
		return ""
	}
	return `,"ttl_seconds":` + ttl
}

func cmdRouteLock(inv *invocation, stdout, stderr io.Writer) int {
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	machine := strings.TrimSpace(inv.flagVal("--machine"))
	model := strings.TrimSpace(inv.modelWant)
	if machine == "" || model == "" {
		inv.setErr("usage", "missing_flag", "`route lock` 要 --machine 与 --model")
		fmt.Fprintf(stderr, "%s: 用法 %s route lock --machine <机> --model <名> [--ttl <秒>] --yes\n", progName, progName)
		return exitUsage
	}
	body := fmt.Sprintf(`{"machine":%s,"model":%s,"locked":true%s}`, jstr(machine), jstr(model), routeLockTTLPart(inv))
	if inv.dryRun {
		fmt.Fprintln(stdout, schedPlanHeader)
		fmt.Fprintf(stdout, "  动作     : %s route lock\n", progName)
		fmt.Fprintf(stdout, "  危险档   : %s（可逆 —— 解锁即回弹性）\n", dangerD2)
		fmt.Fprintf(stdout, "  目标     : %s → 只服务 %s\n", machine, model)
		fmt.Fprintf(stdout, "  请求     : POST %s/api/fleet/lock  %s\n", newClient().base, body)
		fmt.Fprintln(stderr, "（--dry-run：只出计划件 · 零副作用）")
		return exitOK
	}
	if rc := guardedControlConfirmGate(inv, stderr, machine); rc != exitOK {
		return rc
	}
	status, resp, err := postJSON(newClient(), "/api/fleet/lock", body)
	if err != nil {
		inv.setErr("upstream_error", "route_lock_failed", err.Error())
		fmt.Fprintf(stderr, "%s: POST /api/fleet/lock ⇒ %v\n主控原样响应: %s\n", progName, err, strings.TrimSpace(resp))
		return exitFail
	}
	fmt.Fprintf(stdout, "%s route lock：%s → %s（HTTP %d）\n", progName, machine, model, status)
	fmt.Fprintf(stderr, "生效语义 = 即时（锁表 (mtime,size) 热读 ⇒ 锁/解不必重启）\n")
	return exitOK
}

func cmdRouteUnlock(inv *invocation, stdout, stderr io.Writer) int {
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	machine := strings.TrimSpace(inv.flagVal("--machine"))
	if machine == "" {
		inv.setErr("usage", "missing_flag", "`route unlock` 要 --machine")
		fmt.Fprintf(stderr, "%s: 用法 %s route unlock --machine <机> --yes\n", progName, progName)
		return exitUsage
	}
	body := fmt.Sprintf(`{"machine":%s,"locked":false}`, jstr(machine))
	if inv.dryRun {
		fmt.Fprintln(stdout, schedPlanHeader)
		fmt.Fprintf(stdout, "  动作     : %s route unlock\n", progName)
		fmt.Fprintf(stdout, "  目标     : %s 恢复弹性（不再限定模型）\n", machine)
		fmt.Fprintf(stdout, "  请求     : POST %s/api/fleet/lock  %s\n", newClient().base, body)
		return exitOK
	}
	if rc := guardedControlConfirmGate(inv, stderr, machine); rc != exitOK {
		return rc
	}
	status, resp, err := postJSON(newClient(), "/api/fleet/lock", body)
	if err != nil {
		inv.setErr("upstream_error", "route_unlock_failed", err.Error())
		fmt.Fprintf(stderr, "%s: POST /api/fleet/lock ⇒ %v\n主控原样响应: %s\n", progName, err, strings.TrimSpace(resp))
		return exitFail
	}
	fmt.Fprintf(stdout, "%s route unlock：%s 已恢复弹性（HTTP %d）\n", progName, machine, status)
	return exitOK
}

func cmdRouteLocks(inv *invocation, stdout, stderr io.Writer) int {
	status, body, err := sendJSON(newClient(), "GET", "/api/fleet/locks", "")
	if err != nil {
		inv.setErr("upstream_error", "route_locks_failed", err.Error())
		fmt.Fprintf(stderr, "%s: GET /api/fleet/locks ⇒ %v（HTTP %d）\n", progName, err, status)
		return exitFail
	}
	var resp struct {
		Locks []struct {
			Machine string `json:"machine"`
			Model   string `json:"model"`
			Expires string `json:"expires_at"`
		} `json:"locks"`
		Degraded bool `json:"degraded"`
	}
	if jerr := json.Unmarshal([]byte(body), &resp); jerr != nil {
		inv.setErr("upstream_error", "bad_locks_payload", jerr.Error())
		fmt.Fprintf(stderr, "%s: 载荷解析失败 ⇒ 不给结论\n", progName)
		return exitFail
	}
	if resp.Degraded {
		fmt.Fprintf(stderr, "%s: ⚠ 锁表坏件 ⇒ 主控按无锁运行（degraded=true）\n", progName)
	}
	if len(resp.Locks) == 0 {
		fmt.Fprintf(stdout, "%s route locks：无锁行（全部设备按弹性路由）\n", progName)
		return exitOK
	}
	rows := make([]map[string]string, 0, len(resp.Locks))
	for _, l := range resp.Locks {
		until := l.Expires
		if until == "" {
			until = "永久"
		}
		rows = append(rows, map[string]string{"machine": l.Machine, "model": l.Model, "expires_at": until})
	}
	return listCmd(inv, stdout, stderr, []string{"machine", "model", "expires_at"}, rows)
}
