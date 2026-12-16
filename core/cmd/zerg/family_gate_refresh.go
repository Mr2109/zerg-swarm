// family_gate_refresh.go —— `zerg gate refresh`：一条命令刷**全部派生判据件**（task-…349848000）。
//
// 病（实证）：改一门脚本后，派生件（判据注册表 / 受影响面 / 写盘点 / 结转账）会「缓存键过期」，
// 表现为**一串与本次改动无关的门变红**。2026-10-26 一轮里就是门64/79/84/131 四红，
// 逐个手工 `--emit` 才转绿 —— 而 `zerg gate --help` 里根本没有「刷派生件」这条命令。
//
// 治法：按**依赖序**跑一遍各判据自己的 `--emit`，随后各跑一次自证（`--check` 或不带旗标），
// 任一 emit/自证非 0 ⇒ 本条命令非 0（不吞错、不假绿）。
//
// ★ 为什么用子进程 `zerg gate check <名> --emit` 而不是进程内直调函数：
//
//	进程内直调会绕过 `gate check` 壳上的锁/路径边界/类判等既有语义；
//	refresh 要的正是「与手工逐条跑**逐字相同**的那条真路径」，只把「逐条」变成「一条」。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// gateRefreshStep —— 刷新链的一步。
type gateRefreshStep struct {
	Check  string   // 判据名（= `zerg gate check <名>` 的键）
	What   string   // 人读：它负责哪份派生件
	Emit   []string // 生成参
	Verify []string // 自证参（nil ⇒ 不带旗标跑一次）
}

// gateRefreshChain —— 依赖序（后面的读前面的产物，顺序不可换）。
var gateRefreshChain = []gateRefreshStep{
	{"gen-gap-ledger", "结转账（缺口 → 按版台账）", []string{"--emit"}, []string{"--check"}},
	{"check-judge-registry", "判据注册表（派生半）", []string{"--emit"}, []string{"--check"}},
	{"check-affected-map", "受影响面声明表（件面＋步面）", []string{"--emit"}, []string{"--check"}},
	{"check-write-inventory", "写盘点（声明面 ↔ 实践面）", []string{"--emit"}, nil},
}

var gateRefreshFields = []string{"step", "what", "emit_rc", "verify", "verify_rc", "result"}

// cmdGateRefresh —— `zerg gate refresh [--dry-run | --yes] [--only <判据名>] [--json <字段>]`。
func cmdGateRefresh(inv *invocation, stdout, stderr io.Writer) int {
	tail := inv.orig
	if len(inv.path) <= len(inv.orig) {
		tail = inv.orig[len(inv.path):]
	}
	known := map[string]bool{"--dry-run": true, "--yes": true, "--json": true, "--only": true,
		"--timeout": true, "--cancel-on-interrupt": true, "--node": true}
	dryRun := false
	only := ""
	for i := 0; i < len(tail); i++ {
		a := tail[i]
		if !strings.HasPrefix(a, "-") {
			fmt.Fprintf(stderr, "%s: `gate refresh` 不收位置参数（给了 %q）⇒ 退码 2\n", progName, a)
			return exitUsage
		}
		name := a
		if k := strings.Index(a, "="); k >= 0 {
			name = a[:k]
		}
		if !known[name] {
			fmt.Fprintf(stderr, "✗ 未知参数: %s\n", a)
			return exitUsage
		}
		switch name {
		case "--dry-run":
			dryRun = true
		case "--only":
			if k := strings.Index(a, "="); k >= 0 {
				only = a[k+1:]
			} else if i+1 < len(tail) {
				i++
				only = tail[i]
			}
		case "--timeout":
			if i+1 < len(tail) {
				i++ // 全局旗标：值由全局面消费，这里只吞下
			}
		}
	}

	// ★ 写面闸：走全仓统一的 writeGuardYes（`--dry-run` 与 `--yes` 互斥、且**二者皆无即拒执**）。
	//   写盘点判据逐条核这两件事（`readonly_flag` 必须真读 `inv.dryRun` · `gated_by` 必须真调它）——
	//   自己手写一遍 if 会判「旗标是摆设 / 声明与代码不符」（本命令首跑就是这么被抓住的）。
	if rc := writeGuardYes(inv, stderr); rc != exitOK {
		return rc
	}
	dryRun = inv.dryRun

	self, err := os.Executable()
	if err != nil {
		fmt.Fprintf(stderr, "%s: 取不到自身可执行文件路径，判不了 ⇒ 退码 2（%v）\n", progName, err)
		return exitUsage
	}

	runOne := func(args ...string) (int, string) {
		cmd := exec.Command(self, args...)
		cmd.Env = os.Environ()
		var out, errb strings.Builder
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		rc := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				rc = ee.ExitCode()
			} else {
				rc = 1
			}
		}
		txt := strings.TrimSpace(out.String())
		if e := strings.TrimSpace(errb.String()); e != "" {
			if txt != "" {
				txt += "\n"
			}
			txt += e
		}
		return rc, txt
	}

	rows := []map[string]string{}
	worst := exitOK
	for _, s := range gateRefreshChain {
		if only != "" && s.Check != only {
			continue
		}
		row := map[string]string{"step": s.Check, "what": s.What, "emit_rc": "-", "verify": "-", "verify_rc": "-", "result": ""}
		if dryRun {
			row["result"] = "计划（--dry-run 未执行）"
			rows = append(rows, row)
			continue
		}
		emitArgs := append([]string{"gate", "check", s.Check}, s.Emit...)
		rc, txt := runOne(emitArgs...)
		row["emit_rc"] = fmt.Sprintf("%d", rc)
		if rc != 0 {
			row["result"] = "生成失败"
			worst = rc
			if txt != "" {
				fmt.Fprintf(stderr, "✗ %s --emit 失败（rc=%d）：\n%s\n", s.Check, rc, indentTail(txt, 12))
			}
			rows = append(rows, row)
			continue
		}
		if s.Verify == nil {
			row["verify"] = "（该判据无 --check：跑一次不带旗标）"
		}
		verifyArgs := append([]string{"gate", "check", s.Check}, s.Verify...)
		vrc, vtxt := runOne(verifyArgs...)
		row["verify"] = strings.Join(verifyArgs[2:], " ")
		if row["verify"] == "" {
			row["verify"] = "（不带旗标）"
		}
		row["verify_rc"] = fmt.Sprintf("%d", vrc)
		if vrc != 0 {
			row["result"] = "自证红"
			worst = vrc
			if vtxt != "" {
				fmt.Fprintf(stderr, "✗ %s 自证失败（rc=%d）：\n%s\n", s.Check, vrc, indentTail(vtxt, 12))
			}
		} else {
			row["result"] = "绿"
		}
		rows = append(rows, row)
	}

	if only != "" && len(rows) == 0 {
		fmt.Fprintf(stderr, "%s: --only %q 不在刷新链里（可选：%s）\n", progName, only, gateRefreshChainNames())
		return exitUsage
	}

	if inv.jsonGiven {
		b, _ := json.MarshalIndent(rows, "", "  ")
		fmt.Fprintln(stdout, string(b))
	} else {
		if dryRun {
			fmt.Fprintf(stdout, "%s: 刷新链 %d 步（--dry-run · 未写盘）\n", progName, len(rows))
		} else {
			fmt.Fprintf(stdout, "%s: 刷新链 %d 步（依赖序）\n", progName, len(rows))
		}
		for _, r := range rows {
			fmt.Fprintf(stdout, "  %-24s %-28s emit=%s verify=%s(%s) ⇒ %s\n",
				r["step"], r["what"], r["emit_rc"], r["verify"], r["verify_rc"], r["result"])
		}
	}
	if worst != exitOK {
		fmt.Fprintf(stderr, "%s: 刷新链有步骤非 0 ⇒ 本条命令退码 %d（不吞错）\n", progName, worst)
	}
	return worst
}

func gateRefreshChainNames() string {
	ns := make([]string, 0, len(gateRefreshChain))
	for _, s := range gateRefreshChain {
		ns = append(ns, s.Check)
	}
	return strings.Join(ns, " / ")
}

// indentTail —— 失败输出取末 12 行并缩进，避免把整段日志糊到屏幕上。
func indentTail(s string, n int) string {
	ls := strings.Split(strings.TrimSpace(s), "\n")
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	for i := range ls {
		ls[i] = "    " + ls[i]
	}
	return strings.Join(ls, "\n")
}
