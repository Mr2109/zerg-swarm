// family_gate_ps.go —— `zerg gate ps`：门进程 + 门锁的**现读快照**（只读 · 立即返回）。
//
// 面（缺口 `GAP-20261011-05`）：门跑在飞时人只看得见「有/没有」，看不见**谁在跑、跑什么、锁归谁**。
// 本命令把两段现读数据拼成一张表：
//
//	① 进程段：复用 `gateReapScan()`（读 `ps -Ao pid=,ppid=,pcpu=,etime=,command=` 后只挑门进程）
//	   ＋ `gateReapRoots`/`gateReapLineage`/`workersUnder` ⇒ 每根一行（pid/ppid/orphan/etime/pcpu/
//	   token/lineage/work/cmd）。读不到进程表 ⇒ **判不了 ⇒ 退 8**（✗ 不当「零进程」）。
//	② 锁段：`gateLockRead()` 的**真读数**（flock 现读 ＋ 持锁 pid 活性 ＋ lstart 对拍 三合一）
//	   ⇒ 一行十格（lock_held / lock_state / lock_file / lock_pid_alive / lock_start_match /
//	   lock_probe / lock_pid / lock_start / lock_step / lock_cmd）。人面也印（`锁：…` 一行）。
//	   ★ 锁件**常驻不删是设计** ⇒「件在」≠「有人持锁」—— 旧版只 ReadFile 就判 yes 是假读数。
//
// 四条口径：① **只读**——不杀不删不写（动作面归 `gate reap`；锁探针只 `F_GETLK`，零锁状态变更）；
// ② 拿不准就退 8（✗ 不假绿）；锁探针拿不准 ⇒ 该格 `unknown`（✗ 二值化）；
// ③ `--json` 走现成 `listCmd`（✗ 不自造字段表）；④ 零私有绝对路径。
package main

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// gatePSFields —— `gate ps --json` 的全部字段（进程段 10 格 ＋ 锁段 10 格）。
//
// ★ 锁段 10 格的语义（P1 · 2026-10-27 真读数修正）：前五格 `lock_state/lock_file/
// lock_pid_alive/lock_start_match/lock_probe` 是**证据格**（这一格读数怎么来的）；
// `lock_held` = 三合一（flock 现读 ∧ pid 活 ∧ lstart 对）；`lock_pid/lock_start/
// lock_step/lock_cmd` 是**锁件记载**（可能是上一趟残留）—— 只有 `lock_held=yes`
// 时才可归信于本趟。
var gatePSFields = []string{"pid", "ppid", "root", "orphan", "etime", "pcpu", "token", "lineage",
	"work", "cmd", "lock_held", "lock_state", "lock_file", "lock_pid_alive", "lock_start_match",
	"lock_probe", "lock_pid", "lock_start", "lock_step", "lock_cmd"}

// cmdGatePS —— `zerg gate ps [--json <字段>]`。签名与 `cmdGateReap` 同形。
func cmdGatePS(inv *invocation, stdout, stderr io.Writer) int {
	// ★ 修 B-1（P1）：判位置参数**只看 `inv.args`**（解析面已经把旗标值摘走）。
	//   修前判的是**原始 tail**（`inv.orig[len(inv.path):]`，含 `--json` 的**值**）⇒ 文档登记的
	//   用法串 `zerg gate ps --json <字段>`（空格形式）**恒退 2**，与 `gate progress --json alive`
	//   可用自相矛盾（同一解析面，纯自伤）。本支现在是**冗余**保险（全局面 `main.go` 的
	//   `declaresNoPositional` 已在 `cmd.run` 之前拦同一档）—— 留着只为保住本命令自己的判词。
	if len(inv.args) > 0 {
		inv.setErr("usage", "extra_args", "多余位置参数")
		fmt.Fprintf(stderr, "%s: `gate ps` 不收位置参数（给了 %q）⇒ 退码 2\n", progName, inv.args[0])
		return exitUsage
	}

	gate, ok := gateReapScan()
	if !ok {
		inv.setErr("blocked", "ps_unreadable", "进程表读不到")
		fmt.Fprintf(stderr, "%s: `ps` 取不到/为空 ⇒ 判不了 ⇒ **不给结论（退码 8）**（读不到不当没有）\n", progName)
		return exitBlocked
	}
	allPPID, cmds := gateReapAllPPID(), gateReapAllCmds()
	rows := []map[string]string{}
	for _, r := range gateReapRoots(gate) {
		gp := gate[r]
		ls := []string{}
		for _, p := range gateReapLineage(r, allPPID, gate) {
			ls = append(ls, strconv.Itoa(p))
		}
		rows = append(rows, map[string]string{
			"pid":     strconv.Itoa(r),
			"ppid":    strconv.Itoa(gp.ppid),
			"root":    strconv.Itoa(r),
			"orphan":  boolAbbr(gp.ppid == 1),
			"etime":   gp.etime,
			"pcpu":    strconv.FormatFloat(gp.pcpu, 'f', 1, 64),
			"token":   dashIfEmpty(gp.tok),
			"lineage": strings.Join(ls, ","),
			"work":    strconv.Itoa(workersUnder(r, allPPID, cmds)),
			"cmd":     gp.cmd,
		})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i]["pid"] < rows[j]["pid"] })
	procs := len(rows)   // 进程根数（★ 锁行**不算**进程 —— 修前 `len(rows)-1` 是靠「锁行最后」凑的）
	lk := gateLockRead() // 一次真读数（flock 现读 ＋ pid 活性 ＋ lstart 对拍）
	rows = append(rows, gatePSLockRow(lk))

	if !inv.jsonGiven {
		// ★ 修 B-2（P1）：人面必须把锁印出来（修前只印 pid/etime/pcpu/cmd ⇒ 锁行四格全空
		//   ⇒ 只多一行空白；假读数在机器面才可见，人面连「有锁件」都看不到）。
		fmt.Fprintf(stdout, "%s: 门进程 %d 根（现读快照 · 只读）\n", progName, procs)
		for _, r := range rows[:procs] {
			fmt.Fprintf(stdout, "  %s	%s	%s	%s\n", r["pid"], r["etime"], r["pcpu"], r["cmd"])
		}
		fmt.Fprintf(stdout, "  %s\n", gatePSLockHuman(lk))
		// ★ 三态（2026-10-27 拍）：锁态判不了 ⇒ 不给结论（退码 8）。
		//   不许用 0 把 unknown 洗成「没事」——读数已照印，结论另行表态。
		if lk.State == "unknown" || lk.Held == "unknown" {
			inv.setErr("blocked", "lock_state_unknown", "锁态判不了："+lk.Why)
			fmt.Fprintf(stderr, "%s: 锁态 unknown（%s）⇒ 判不了 ⇒ **不给结论（退码 8）**\n", progName, lk.Why)
			return exitBlocked
		}
		return exitOK
	}
	if len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	rc := listCmd(inv, stdout, stderr, gatePSFields, rows)
	if lk.State == "unknown" || lk.Held == "unknown" {
		inv.setErr("blocked", "lock_state_unknown", "锁态判不了："+lk.Why)
		fmt.Fprintf(stderr, "%s: 锁态 unknown（%s）⇒ 判不了 ⇒ **不给结论（退码 8）**\n", progName, lk.Why)
		return exitBlocked
	}
	return rc
}

// gatePSLockRow —— 锁段一行（10 键）：证据格 ＋ 三合一 `lock_held` ＋ 锁件记载。
//
// ★ 修前这里只 `os.ReadFile` 成功就判 `lock_held=yes` ⇒「件在」被读成「有人持锁」（假读数）。
// 现在全部读数来自 `gateLockRead()`（flock 现读 ＋ pid 活性 ＋ lstart 对拍 · 只读零变更）。
func gatePSLockRow(lk gateLockInfo) map[string]string {
	return map[string]string{
		"lock_held":        lk.Held,
		"lock_state":       lk.State,
		"lock_file":        lk.FileState,
		"lock_pid_alive":   lk.PidAlive,
		"lock_start_match": lk.StartMatch,
		"lock_probe":       lk.Probe,
		"lock_pid":         lockPidText(lk.Pid),
		"lock_start":       lockDash(lk.Start),
		"lock_step":        lockDash(lk.Step), // 现行 perl 写手不写此行 ⇒ 保持 "-"
		"lock_cmd":         lockDash(lk.Cmd),
	}
}

// lockDash —— 锁件记载的空值 ⇒ `-`（★ 与 `dashIfEmpty`（「（取不到）」）**分开**：锁段这一格
// 的既有契约值是 `-`，且「锁件里没写这一行」≠「读不到锁件」）。
func lockDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

// lockPidText —— 锁件记载的 pid ⇒ 文本（无记载 ⇒ `-`，✗ 不印 `0`）。
func lockPidText(pid int) string {
	if pid <= 0 {
		return "-"
	}
	return strconv.Itoa(pid)
}

// gatePSLockHuman —— 人面锁行（§3.5）：五种形态各一句，**判不出必须说出来**。
func gatePSLockHuman(lk gateLockInfo) string {
	switch lk.Held {
	case "yes":
		return fmt.Sprintf("锁：held（pid %d · 起 %s · 步 %s · 件 %s）",
			lk.Pid, lockDash(lk.Start), lockDash(lk.Step), lk.Path)
	case "no":
		switch lk.FileState {
		case "absent":
			return fmt.Sprintf("锁：free —— 无锁件（只读面不建件 · %s）", lk.Path)
		}
		if lk.PidAlive == "no" {
			return fmt.Sprintf("锁：free —— 锁件在、无人持锁（上一趟残留：pid %d 已不在进程表 · %s）",
				lk.Pid, lk.Path)
		}
		return fmt.Sprintf("锁：free —— 锁件在、无人持锁（件 %s）", lk.Path)
	default:
		return fmt.Sprintf("锁：unknown —— %s · flock 现读=%s · 件 %s", lk.Why, lk.State, lk.Path)
	}
}
