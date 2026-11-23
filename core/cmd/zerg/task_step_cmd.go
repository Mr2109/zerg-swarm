package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/api"
)

// cmdTaskStepAdd —— `zerg task step add <任务id> --do <一句> --check-cmd <一条命令> [--yes]`（第四片）。
// 把新步追加进任务件的 steps[]：N = 现有最大 N + 1，done=false；写了才打印新步号。
func cmdTaskStepAdd(inv *invocation, stdout, stderr io.Writer) int {
	// ① 干跑与执行自相矛盾 ⇒ 用法错 2。
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	// ② 目标：位置参数一个任务 id。
	if len(inv.args) == 0 {
		inv.setErr("usage", "missing_target", "缺任务 id")
		fmt.Fprintf(stderr, "%s: `task step add` 要一个任务 id（先 `zerg task ls`）\n", progName)
		return exitUsage
	}
	if len(inv.args) > 1 {
		inv.setErr("usage", "too_many_targets", "只收一个任务 id")
		fmt.Fprintf(stderr, "%s: 只收一个任务 id，收到 %d 个\n", progName, len(inv.args))
		return exitUsage
	}
	id := strings.TrimSpace(inv.args[0])

	// ③ --do 与 --check 必填（逐字去空白后非空）。
	do := strings.TrimSpace(inv.flagVal("--do"))
	if do == "" {
		inv.setErr("usage", "missing_do", "缺 --do（这一步做什么，一句）")
		fmt.Fprintf(stderr, "%s: `task step add` 缺 `--do` —— 要一句「这一步做什么」\n", progName)
		return exitUsage
	}
	check := strings.TrimSpace(inv.flagVal("--check-cmd"))
	if check == "" {
		inv.setErr("usage", "missing_check", "缺 --check（怎么验，一条可直接照抄的命令）")
		fmt.Fprintf(stderr, "%s: `task step add` 缺 `--check` —— 要一条「怎么验」的可直接照抄命令\n", progName)
		return exitUsage
	}

	// ③-1 check 可机检：拒自然语言 + 拒弱证据源（CLI 侧自写轻校验，不依赖 api 包）。
	if rejected, why := stepCheckMachinesafeRejects(check); rejected {
		inv.setErr("usage", "check_not_machine_readable", why)
		fmt.Fprintf(stderr, "%s: `--check` 不可机检：%s —— 要一条能产出「非空产物 + 可断言」的命令\n", progName, why)
		return exitUsage
	}

	// ④ 写面：确认档先于「碰账」，缺 --confirm / 缺 --yes 一律在读账之前判完。
	if !inv.dryRun {
		host := taskDoneHost()
		if !inv.confirmGiven || inv.confirm != host {
			msg := fmt.Sprintf("确认值不匹配本机（--confirm 给的是 %q，本机短主机名是 %q）⇒ 不执行", inv.confirm, host)
			if !inv.confirmGiven {
				msg = fmt.Sprintf("`task step add` 是 D3 档 —— 缺 --confirm=%s ⇒ 不执行", host)
			}
			inv.setErr("usage", "confirm_mismatch", msg)
			fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
			fmt.Fprintf(stderr, "`--confirm` 的值必须与本机短主机名逐字相同（%s）—— 给错值一律拒绝，不许「当没给」\n", host)
			return exitUsage
		}
		if !inv.yes {
			inv.setErr("usage", "yes_required", "D3 档缺 --yes ⇒ 不执行")
			fmt.Fprintf(stderr, "%s: `task step add` 是 D3 档 —— 缺 --yes ⇒ 不执行\n", progName)
			return exitUsage
		}
	}

	// ★ 控制面优先（主控在跑时真相在它内存里，改盘会被覆盖）
	if handled, rc := stepMutateViaMaster(inv, stdout, stderr, id, "add", 0, do, check); handled {
		if rc == exitOK {
			fmt.Fprintf(stdout, "zerg task step add %s 已写入新步（控制面）：%s\n", id, do)
		}
		return rc
	}
	// ⑤ 读账、定位任务。
	doc, _, err := taskDoneReadLedger()
	if err != nil {
		inv.setErr("blocked", "ledger_unreadable", err.Error())
		fmt.Fprintf(stderr, "%s: 读不到任务账：%v\n", progName, err)
		return exitBlocked
	}
	task, _, _ := taskDoneFind(doc, id)
	if task == nil {
		inv.setErr("blocked", "task_not_found", "任务不存在")
		fmt.Fprintf(stderr, "%s: 账里没有任务 %q（`zerg task ls` 看现存 id）\n", progName, id)
		return exitBlocked
	}

	// ⑥ 取出该任务本身序列化，喂给解析（只认其中的 steps 段）。
	raw, err := json.Marshal(task)
	if err != nil {
		inv.setErr("upstream_error", "encode_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 任务序列化失败：%v\n", progName, err)
		return exitFail
	}
	d, perr := taskStepsParse(raw)
	if perr != nil {
		inv.setErr("blocked", "steps_unparseable", perr.Error())
		fmt.Fprintf(stderr, "%s: %v\n", progName, perr)
		return exitBlocked
	}

	// ⑦ 干跑：只算出 N、打印计划，不写盘。
	if inv.dryRun {
		n := taskStepNextN(d)
		fmt.Fprintln(stdout, "计划件（--dry-run · 零副作用 —— 未执行、未改任何状态）")
		fmt.Fprintf(stdout, "  动作     : %s task step add\n", progName)
		fmt.Fprintf(stdout, "  危险档   : %s\n", dangerD3)
		fmt.Fprintf(stdout, "  目标     : %s\n", id)
		fmt.Fprintf(stdout, "  新步号   : N=%d\n", n)
		fmt.Fprintf(stdout, "  do       : %s\n", do)
		fmt.Fprintf(stdout, "  check    : %s\n", check)
		// 干跑不改 changed（未落盘）。
		return exitOK
	}

	// ⑧ 真跑：追加新步、回写整份任务件（保持其它字段字节不变）。
	n := taskStepNextN(d)
	d.Steps = append(d.Steps, taskStep{
		N:     n,
		Do:    do,
		Check: check,
		Done:  false,
	})
	d.Steps = taskStepsSortN(d.Steps)
	task["steps"] = d.Steps
	out, err := json.Marshal(doc)
	if err != nil {
		inv.setErr("upstream_error", "encode_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 账序列化失败：%v\n", progName, err)
		return exitFail
	}
	if err := taskDoneWriteAtomic(taskDoneLedgerPath(), out); err != nil {
		inv.setErr("upstream_error", "write_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 落账失败（盘上仍是旧账）：%v\n", progName, err)
		return exitFail
	}

	// ⑨ 读回确认：新步 N 存在且 do/check 逐字一致。
	doc2, _, rerr := taskDoneReadLedger()
	if rerr != nil {
		inv.setErr("upstream_error", "readback_failed", rerr.Error())
		fmt.Fprintf(stderr, "%s: 写后读回失败 ⇒ 不给结论：%v\n", progName, rerr)
		return exitFail
	}
	t2, _, _ := taskDoneFind(doc2, id)
	if t2 == nil {
		inv.setErr("upstream_error", "readback_mismatch", "读回找不到该任务")
		fmt.Fprintf(stderr, "%s: 读回找不到任务 %q ⇒ 不给结论\n", progName, id)
		return exitFail
	}
	if raw2, err2 := json.Marshal(t2); err2 == nil {
		d2, perr2 := taskStepsParse(raw2)
		if perr2 == nil {
			found := false
			for _, s := range d2.Steps {
				if s.N == n && s.Do == do && s.Check == check && !s.Done {
					found = true
					break
				}
			}
			if !found {
				inv.setErr("upstream_error", "readback_mismatch", "写后读回与新步不一致")
				fmt.Fprintf(stderr, "%s: 写后读回与新步不一致 ⇒ 不给结论\n", progName)
				return exitFail
			}
		}
	}

	changed := true
	inv.changed = &changed
	fmt.Fprintf(stdout, "%s task step add %s 已写入新步 N=%d（do=%s check=%s，done=false）\n", progName, id, n, do, check)
	return exitOK
}

// cmdTaskStepDone —— `zerg task step done <任务id> --n <步号> --evidence <三格> [--yes]`（第四片）。
// 把指定 N 的步标 done=true，并把证据串原样存进该步（新增字段 evidence，omitempty）。
func cmdTaskStepDone(inv *invocation, stdout, stderr io.Writer) int {
	// ① 干跑与执行自相矛盾 ⇒ 用法错 2。
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	// ② 目标：位置参数一个任务 id。
	if len(inv.args) == 0 {
		inv.setErr("usage", "missing_target", "缺任务 id")
		fmt.Fprintf(stderr, "%s: `task step done` 要一个任务 id（先 `zerg task ls`）\n", progName)
		return exitUsage
	}
	if len(inv.args) > 1 {
		inv.setErr("usage", "too_many_targets", "只收一个任务 id")
		fmt.Fprintf(stderr, "%s: 只收一个任务 id，收到 %d 个\n", progName, len(inv.args))
		return exitUsage
	}
	id := strings.TrimSpace(inv.args[0])

	// ③ --n 必填：正整数。
	nStr := strings.TrimSpace(inv.flagVal("--n"))
	if nStr == "" {
		inv.setErr("usage", "missing_n", "缺 --n（步号，正整数）")
		fmt.Fprintf(stderr, "%s: `task step done` 缺 `--n` —— 要一个正整数步号\n", progName)
		return exitUsage
	}
	n, err := strconv.Atoi(nStr)
	if err != nil || n < 1 {
		inv.setErr("usage", "bad_n", "--n 不是正整数")
		fmt.Fprintf(stderr, "%s: `--n` 的值 %q 不是正整数步号 ⇒ 不算\n", progName, nStr)
		return exitUsage
	}

	// ④ --evidence 必填（三格证据）：复用 ParseDoneEvidence 做同样的三格校验（cmd= / rc= / reading=），
	//   缺格或 rc 不是整数 ⇒ 退码 2 并说明缺什么。步级把任务 id 当 taskID、步序号当 stepID 传进去。
	evRaw := inv.flagVal("--evidence")
	if _, err := api.ParseDoneEvidence(evRaw, id, "", strconv.Itoa(n), ""); err != nil {
		inv.setErr("usage", "bad_evidence", err.Error())
		fmt.Fprintf(stderr, "%s: %v\n", progName, err)
		return exitUsage
	}

	// ⑤ 确认档先于「碰账」。
	if !inv.dryRun {
		host := taskDoneHost()
		if !inv.confirmGiven || inv.confirm != host {
			msg := fmt.Sprintf("确认值不匹配本机（--confirm 给的是 %q，本机短主机名是 %q）⇒ 不执行", inv.confirm, host)
			if !inv.confirmGiven {
				msg = fmt.Sprintf("`task step done` 是 D3 档 —— 缺 --confirm=%s ⇒ 不执行", host)
			}
			inv.setErr("usage", "confirm_mismatch", msg)
			fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
			fmt.Fprintf(stderr, "`--confirm` 的值必须与本机短主机名逐字相同（%s）—— 给错值一律拒绝，不许「当没给」\n", host)
			return exitUsage
		}
		if !inv.yes {
			inv.setErr("usage", "yes_required", "D3 档缺 --yes ⇒ 不执行")
			fmt.Fprintf(stderr, "%s: `task step done` 是 D3 档 —— 缺 --yes ⇒ 不执行\n", progName)
			return exitUsage
		}
	}

	// ⑥ 读账、定位任务。
	doc, _, err := taskDoneReadLedger()
	if err != nil {
		inv.setErr("blocked", "ledger_unreadable", err.Error())
		fmt.Fprintf(stderr, "%s: 读不到任务账：%v\n", progName, err)
		return exitBlocked
	}
	task, _, _ := taskDoneFind(doc, id)
	if task == nil {
		inv.setErr("blocked", "task_not_found", "任务不存在")
		fmt.Fprintf(stderr, "%s: 账里没有任务 %q（`zerg task ls` 看现存 id）\n", progName, id)
		return exitBlocked
	}

	raw, err := json.Marshal(task)
	if err != nil {
		inv.setErr("upstream_error", "encode_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 任务序列化失败：%v\n", progName, err)
		return exitFail
	}
	d, perr := taskStepsParse(raw)
	if perr != nil {
		inv.setErr("blocked", "steps_unparseable", perr.Error())
		fmt.Fprintf(stderr, "%s: %v\n", progName, perr)
		return exitBlocked
	}

	// ⑦ 干跑：只算结果，不写盘。
	if inv.dryRun {
		if _, ok := taskStepFindN(d, n); !ok {
			fmt.Fprintf(stdout, "计划件（--dry-run · 零副作用）：步号 N=%d 不存在（盘上一字节未改）\n", n)
			return exitUsage
		}
		if s, ok := taskStepFindN(d, n); ok {
			if s.Done {
				fmt.Fprintf(stdout, "计划件（--dry-run · 零副作用）：N=%d 已是 done（幂等，盘上一字节未改）\n", n)
			} else {
				fmt.Fprintf(stdout, "计划件（--dry-run · 零副作用）：将 N=%d 标 done=true、evidence=%q\n", n, evRaw)
			}
		}
		return exitOK
	}

	// ⑧ 真跑：主控在跑 ⇒ 走控制面（G19：只写盘会被主控内存覆盖）；打不到主控才回落盘面。
	if handled, rc := stepDoneViaMaster(inv, stdout, stderr, id, n, evRaw); handled {
		if rc != exitOK {
			return rc
		}
		fmt.Fprintf(stdout, "%s task step done %s N=%d 已标 done=true（控制面 · 证据已存入）\n", progName, id, n)
		return exitOK
	}

	// ⑨ 回落：标 done + 存证据（主控未运行）。旧编号注释保持原样。
	if err := taskStepMarkDone(&d, n, evRaw); err != nil {
		inv.setErr("usage", "step_not_found", err.Error())
		fmt.Fprintf(stderr, "%s: %s\n", progName, err)
		return exitUsage
	}
	d.Steps = taskStepsSortN(d.Steps)
	task["steps"] = d.Steps
	out, err := json.Marshal(doc)
	if err != nil {
		inv.setErr("upstream_error", "encode_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 账序列化失败：%v\n", progName, err)
		return exitFail
	}
	if err := taskDoneWriteAtomic(taskDoneLedgerPath(), out); err != nil {
		inv.setErr("upstream_error", "write_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 落账失败（盘上仍是旧账）：%v\n", progName, err)
		return exitFail
	}

	// ⑨ 读回确认：该步 done=true 且 evidence 逐字一致。
	doc2, _, rerr := taskDoneReadLedger()
	if rerr != nil {
		inv.setErr("upstream_error", "readback_failed", rerr.Error())
		fmt.Fprintf(stderr, "%s: 写后读回失败 ⇒ 不给结论：%v\n", progName, rerr)
		return exitFail
	}
	t2, _, _ := taskDoneFind(doc2, id)
	if t2 == nil {
		inv.setErr("upstream_error", "readback_mismatch", "读回找不到该任务")
		fmt.Fprintf(stderr, "%s: 读回找不到任务 %q ⇒ 不给结论\n", progName, id)
		return exitFail
	}
	if raw2, err2 := json.Marshal(t2); err2 == nil {
		d2, perr2 := taskStepsParse(raw2)
		if perr2 == nil {
			s, ok := taskStepFindN(d2, n)
			if !ok || !s.Done || s.Evidence != evRaw {
				inv.setErr("upstream_error", "readback_mismatch", "写后读回与本次不一致")
				fmt.Fprintf(stderr, "%s: 写后读回与本次不一致 ⇒ 不给结论\n", progName)
				return exitFail
			}
		}
	}

	changed := true
	inv.changed = &changed
	fmt.Fprintf(stdout, "%s task step done %s N=%d 已标 done=true（证据已存入）\n", progName, id, n)
	return exitOK
}

// taskStepNextN —— 空步清单 ⇒ 1；否则 max(N)+1（不补空洞）。
func taskStepNextN(d taskStepsDoc) int {
	if len(d.Steps) == 0 {
		return 1
	}
	max := 0
	for _, s := range d.Steps {
		if s.N > max {
			max = s.N
		}
	}
	return max + 1
}

// taskStepFindN —— 在步清单里定位步号 N；命中返回该步与 true，否则返回零值与 false。
func taskStepFindN(d taskStepsDoc, n int) (taskStep, bool) {
	for _, s := range d.Steps {
		if s.N == n {
			return s, true
		}
	}
	return taskStep{}, false
}

// taskStepMarkDone —— 把指定 N 标 done=true，并把证据串原样存进该步。
// 不存在 ⇒ 错误（点名步号）；已 done ⇒ nil（幂等，其余不变）。
func taskStepMarkDone(d *taskStepsDoc, n int, ev string) error {
	if d == nil {
		return errors.New("步清单为空")
	}
	found := false
	already := false
	for i := range d.Steps {
		if d.Steps[i].N == n {
			found = true
			if d.Steps[i].Done {
				already = true
			}
			d.Steps[i].Done = true
			d.Steps[i].Evidence = ev
		}
	}
	if !found {
		return fmt.Errorf("步号 N=%d 不存在（点名：%d）", n, n)
	}
	if already {
		return nil
	}
	return nil
}

// stepCheckMachinesafeRejects —— CLI 侧自写轻校验（不依赖 api 包）：
// 拒自然语言（自己看看/自行检查/手动验…），拒弱证据源（--help / gap show / gap ls / ls / status）。
// 返回 (rejected, why)。onlyMachinesafe 为真 ⇒ 仅接受「可机检、非空产物、可断言」的检查命令。
func stepCheckMachinesafeRejects(check string) (bool, string) {
	c := strings.ToLower(strings.TrimSpace(check))
	if c == "" {
		return true, "空判据"
	}
	// ⓪ 恒真判据：列举类命令（git diff/status/log、ls、zerg … show/ls/steps）必须带断言，
	//    否则「没做也返回 0」（实测 tempdir 任务第 1 步 `git diff -- <件>` 空过判 done）。
	if stepCheckBadTarget(check) {
		return true, "判据指向 /tmp 下的文件（没人会往那儿写）—— 判据要指向仓内产物或 ~/.zerg/state 下的任务产物"
	}
	if stepCheckVacuous(check) {
		return true, "恒真判据：列举类命令不带断言（要 grep -q / test -n / cmp 这类能失败的条件）"
	}

	// ① 自然语言 / 模糊说法 —— 不产出机器可读产物，一律拒。
	for _, kw := range []string{
		"自己看", "自行检", "手动检", "手动验", "自己验", "肉眼", "目测", "目视",
		"随便看", "大致看", "大概", "看一眼", "看一下", "看下", "看看",
		"检查一下", "验证一下", "看情况", "self",
	} {
		if strings.Contains(c, kw) {
			return true, fmt.Sprintf("含自然语言/模糊说法 %q —— 不产出可机检产物", kw)
		}
	}

	// ② 弱证据源（只证明"命令存在"，不证明"跑过"）。
	if strings.Contains(c, "--help") || strings.HasSuffix(c, " -h") || strings.Contains(c, "help ") {
		return true, "弱证据源：--help/help 不证明跑过"
	}
	if strings.HasPrefix(c, "gap show") || strings.HasPrefix(c, "zerg gap show") {
		return true, "弱证据源：gap show 读的是账本自身，不证明判据真跑"
	}
	if (strings.HasPrefix(c, "gap ls") || strings.HasPrefix(c, "zerg gap ls")) && !strings.Contains(c, "--json") {
		return true, "弱证据源：gap ls 裸列举（加 --json 才算可判）"
	}

	// ③ 纯列举（整条就是 ls / xxx status，且没有任何过滤或断言）。
	hasFilter := strings.ContainsAny(c, "|") || strings.Contains(c, "&&") ||
		strings.Contains(c, "grep") || strings.Contains(c, "--json") || strings.Contains(c, "wc ")
	if !hasFilter {
		if c == "ls" || strings.HasPrefix(c, "ls ") {
			return true, "裸 ls 不产出可机检产物"
		}
		if strings.HasSuffix(c, " status") {
			return true, "裸 status 不产出可机检产物"
		}
	}
	return false, ""
}

// taskStepsSortN —— 按步号 N 升序（追加/标 done 后保持有序，供读回确认一致）。
func taskStepsSortN(steps []taskStep) []taskStep {
	out := make([]taskStep, len(steps))
	copy(out, steps)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].N < out[j].N
	})
	return out
}

// cmdTaskStepCheck —— `zerg task step check <任务id> --n <步号> --check-cmd <命令> [--confirm=... --yes]`。
//
// 为什么需要它：步一旦写进任务件，判据就**改不了** —— 只能重建整个任务（2026-11-18 一夜里
// 因为这一点重建了 5+ 条）。这个动作只改该步的 check 字段，不动 do/done/evidence。
func cmdTaskStepCheck(inv *invocation, stdout, stderr io.Writer) int {
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	if len(inv.args) == 0 {
		inv.setErr("usage", "missing_target", "缺任务 id")
		fmt.Fprintf(stderr, "%s: `task step check` 要一个任务 id\n", progName)
		return exitUsage
	}
	id := strings.TrimSpace(inv.args[0])

	nStr := strings.TrimSpace(inv.flagVal("--n"))
	n, err := strconv.Atoi(nStr)
	if nStr == "" || err != nil || n < 1 {
		inv.setErr("usage", "bad_n", "--n 不是正整数")
		fmt.Fprintf(stderr, "%s: `--n` 要给正整数步号\n", progName)
		return exitUsage
	}

	check := strings.TrimSpace(inv.flagVal("--check-cmd"))
	if check == "" {
		inv.setErr("usage", "missing_check", "缺 --check-cmd")
		fmt.Fprintf(stderr, "%s: 缺 `--check-cmd` —— 要一条能真跑的判据命令\n", progName)
		return exitUsage
	}
	// 复用提交面同一套可机检校验（拒自然语言、拒弱证据源、拒裸列举）
	if rejected, why := stepCheckMachinesafeRejects(check); rejected {
		inv.setErr("usage", "check_not_machine_readable", why)
		fmt.Fprintf(stderr, "%s: `--check` 不可机检：%s\n", progName, why)
		return exitUsage
	}

	if !inv.dryRun {
		host := taskDoneHost()
		if !inv.confirmGiven || inv.confirm != host {
			inv.setErr("usage", "confirm_mismatch", "--confirm 必须与本机短主机名逐字相同")
			if !d3InteractiveConfirm(progName, host, os.Stdin, d3StdinIsTTY(), stderr) {
				return exitUsage
			}
			inv.confirm, inv.confirmGiven = host, true
		}
		if !inv.yes {
			inv.setErr("usage", "yes_required", "D3 档缺 --yes ⇒ 不执行")
			fmt.Fprintf(stderr, "%s: 缺 --yes ⇒ 不执行\n", progName)
			return exitUsage
		}
	}

	// ★ 控制面优先：主控在跑时真相在它内存里，直接改盘会被下一次落盘覆盖回去。
	if handled, rc := stepMutateViaMaster(inv, stdout, stderr, id, "check", n, "", check); handled {
		if rc == exitOK {
			fmt.Fprintf(stdout, "zerg task step check %s N=%d 判据已更新（控制面）：%s\n", id, n, check)
		}
		return rc
	}
	doc, _, err := taskDoneReadLedger()
	if err != nil {
		inv.setErr("blocked", "ledger_unreadable", err.Error())
		fmt.Fprintf(stderr, "%s: 读不到任务账：%v\n", progName, err)
		return exitBlocked
	}
	task, _, _ := taskDoneFind(doc, id)
	if task == nil {
		inv.setErr("blocked", "task_not_found", "任务不存在")
		fmt.Fprintf(stderr, "%s: 账里没有任务 %q\n", progName, id)
		return exitBlocked
	}
	raw, err := json.Marshal(task)
	if err != nil {
		inv.setErr("upstream_error", "encode_failed", err.Error())
		return exitFail
	}
	d, perr := taskStepsParse(raw)
	if perr != nil {
		inv.setErr("blocked", "steps_unparseable", perr.Error())
		fmt.Fprintf(stderr, "%s: %v\n", progName, perr)
		return exitBlocked
	}
	hit := false
	for i := range d.Steps {
		if d.Steps[i].N == n {
			d.Steps[i].Check = check
			hit = true
			break
		}
	}
	if !hit {
		inv.setErr("usage", "step_not_found", "步号不存在")
		fmt.Fprintf(stderr, "%s: 任务 %s 没有第 %d 步（先 `zerg task steps %s`）\n", progName, id, n, id)
		return exitUsage
	}
	task["steps"] = d.Steps
	out, err := json.Marshal(doc)
	if err != nil {
		inv.setErr("upstream_error", "encode_failed", err.Error())
		return exitFail
	}
	if err := taskDoneWriteAtomic(taskDoneLedgerPath(), out); err != nil {
		inv.setErr("upstream_error", "write_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 落账失败（盘上仍是旧账）：%v\n", progName, err)
		return exitFail
	}
	if inv.jsonGiven {
		row := map[string]string{"id": id, "n": strconv.Itoa(n), "check": check}
		return selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
	}
	fmt.Fprintf(stdout, "zerg task step check %s N=%d 判据已更新：%s\n", id, n, check)
	return exitOK
}

// cmdTaskStepEdit —— `zerg task step edit <任务id> --n <步号> --do <新文本>`（D3）。
//
// ★ 语义（Mr2109 2026-11-19 拍）：**改 do ⇒ 该步 done/evidence 一律清空、structure_rev 自增**。
// 目标变了，旧证据就不再对应当前目标；不清 = 制造「证据与目标不符」的假完成。
func cmdTaskStepEdit(inv *invocation, stdout, stderr io.Writer) int {
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	if len(inv.args) == 0 {
		inv.setErr("usage", "missing_target", "缺任务 id")
		fmt.Fprintf(stderr, "%s: `task step edit` 要一个任务 id\n", progName)
		return exitUsage
	}
	id := strings.TrimSpace(inv.args[0])

	nStr := strings.TrimSpace(inv.flagVal("--n"))
	n, err := strconv.Atoi(nStr)
	if nStr == "" || err != nil || n < 1 {
		inv.setErr("usage", "bad_n", "--n 不是正整数")
		fmt.Fprintf(stderr, "%s: `--n` 要给正整数步号\n", progName)
		return exitUsage
	}

	do := strings.TrimSpace(inv.flagVal("--do"))
	if do == "" {
		inv.setErr("usage", "missing_do", "缺 --do")
		fmt.Fprintf(stderr, "%s: 缺 `--do` —— 要一句「这一步做什么」\n", progName)
		return exitUsage
	}

	if inv.dryRun {
		fmt.Fprintln(stdout, schedPlanHeader)
		fmt.Fprintf(stdout, "  动作     : %s task step edit\n", progName)
		fmt.Fprintf(stdout, "  危险档   : %s（改任务定义 ⇒ 该步 done/evidence 清空、结构版本 +1；要 --confirm=<任务id> --yes）\n", dangerD3)
		fmt.Fprintf(stdout, "  目标     : %s 第 %d 步 → %q\n", id, n, do)
		fmt.Fprintln(stderr, "（--dry-run：只出计划件 · 零副作用 —— 未改盘上任务件）")
		return exitOK
	}
	if !inv.confirmGiven || inv.confirm != id {
		inv.setErr("usage", "confirm_mismatch", "--confirm 必须与任务 id 逐字相同")
		if !d3InteractiveConfirm(progName, id, os.Stdin, d3StdinIsTTY(), stderr) {
			return exitUsage
		}
		inv.confirm, inv.confirmGiven = id, true
	}
	if !inv.yes {
		inv.setErr("usage", "yes_required", "D3 档缺 --yes ⇒ 不执行")
		fmt.Fprintf(stderr, "%s: 缺 --yes ⇒ 不执行\n", progName)
		return exitUsage
	}

	if handled, rc := stepMutateViaMaster(inv, stdout, stderr, id, "edit", n, do, ""); handled {
		if rc == exitOK {
			fmt.Fprintf(stdout, "zerg task step edit %s N=%d 已更新（控制面）：%s（该步 done/证据已清空）\n", id, n, do)
		}
		return rc
	}
	doc, _, err := taskDoneReadLedger()
	if err != nil {
		inv.setErr("blocked", "ledger_unreadable", err.Error())
		fmt.Fprintf(stderr, "%s: 读不到任务账：%v\n", progName, err)
		return exitBlocked
	}
	task, _, _ := taskDoneFind(doc, id)
	if task == nil {
		inv.setErr("blocked", "task_not_found", "任务不存在")
		fmt.Fprintf(stderr, "%s: 账里没有任务 %q\n", progName, id)
		return exitBlocked
	}
	raw, err := json.Marshal(task)
	if err != nil {
		inv.setErr("upstream_error", "encode_failed", err.Error())
		return exitFail
	}
	d, perr := taskStepsParse(raw)
	if perr != nil {
		inv.setErr("blocked", "steps_unparseable", perr.Error())
		fmt.Fprintf(stderr, "%s: %v\n", progName, perr)
		return exitBlocked
	}
	hit := false
	cleared := false
	for i := range d.Steps {
		if d.Steps[i].N != n {
			continue
		}
		if strings.TrimSpace(d.Steps[i].Do) == do {
			hit = true
			break
		}
		d.Steps[i].Do = do
		d.Steps[i].Text = do
		// 目标变了 ⇒ 旧证据作废（不清就是假完成）
		if d.Steps[i].Done || strings.TrimSpace(d.Steps[i].Evidence) != "" {
			cleared = true
		}
		d.Steps[i].Done = false
		d.Steps[i].Evidence = ""
		hit = true
		break
	}
	if !hit {
		inv.setErr("usage", "step_not_found", "步号不存在")
		fmt.Fprintf(stderr, "%s: 任务 %s 没有第 %d 步（先 `zerg task steps %s`）\n", progName, id, n, id)
		return exitUsage
	}
	task["steps"] = d.Steps
	// 结构版本 +1（UI 靠它判断要不要重拉对话树）
	rev := 0
	if v, ok := task["structure_rev"].(float64); ok {
		rev = int(v)
	}
	task["structure_rev"] = rev + 1
	out, err := json.Marshal(doc)
	if err != nil {
		inv.setErr("upstream_error", "encode_failed", err.Error())
		return exitFail
	}
	if err := taskDoneWriteAtomic(taskDoneLedgerPath(), out); err != nil {
		inv.setErr("upstream_error", "write_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 落账失败（盘上仍是旧账）：%v\n", progName, err)
		return exitFail
	}
	if inv.jsonGiven {
		row := map[string]string{"id": id, "n": strconv.Itoa(n), "do": do, "structure_rev": strconv.Itoa(rev + 1)}
		return selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
	}
	note := ""
	if cleared {
		note = "（该步原 done/证据已清空）"
	}
	fmt.Fprintf(stdout, "zerg task step edit %s N=%d 已更新：%s%s · structure_rev=%d\n", id, n, do, note, rev+1)
	return exitOK
}

// stepMutateViaMaster —— 步的结构变更优先走**控制面**（主控在跑时它是唯一真相）。
//
// 返回 handled=true 表示已由主控处理（rc 为最终退码）；handled=false 表示打不到主控，
// 调用方回落到文件面（主控没在跑时，盘上任务件就是真相）。
// stepDoneViaMaster 步完成走控制面（G19）：只写盘会被主控内存认不得、重启还会被覆盖。
// 返回 (handled, rc)：连不上主控 ⇒ handled=false，由调用方回落盘面。
func stepDoneViaMaster(inv *invocation, stdout, stderr io.Writer, id string, n int, evidence string) (bool, int) {
	q := url.Values{}
	q.Set("action", "done")
	q.Set("n", strconv.Itoa(n))
	q.Set("evidence", evidence)
	path := "/api/tasks/" + url.PathEscape(id) + "/step?" + q.Encode()
	status, body, err := postJSON(newClient(), path, "")
	if err != nil {
		var he *httpError
		if !asHTTP(err, &he) {
			return false, 0 // 连不上 ⇒ 主控没跑，回落盘面
		}
		fmt.Fprintf(stderr, "%s: 主控拒绝步完成（http=%d）：%s\n", progName, status, strings.TrimSpace(string(body)))
		return true, exitBlocked
	}
	_ = body
	return true, exitOK
}

func stepMutateViaMaster(inv *invocation, stdout, stderr io.Writer, id, action string, n int, do, check string) (bool, int) {
	q := url.Values{}
	q.Set("action", action)
	if n > 0 {
		q.Set("n", strconv.Itoa(n))
	}
	if do != "" {
		q.Set("do", do)
	}
	if check != "" {
		q.Set("check", check)
	}
	path := "/api/tasks/" + url.PathEscape(id) + "/step?" + q.Encode()
	status, body, err := postJSON(newClient(), path, "")
	if err != nil {
		var he *httpError
		if !asHTTP(err, &he) {
			return false, 0 // 连接失败 ⇒ 主控没跑，回落到文件面
		}
		status, body = he.status, he.body
	}
	if status == http.StatusOK {
		return true, exitOK
	}
	if status == 0 || status == 404 && strings.Contains(body, "SCHEDULER_NOT_STARTED") {
		return false, 0
	}
	code := errorCodeOf(body)
	inv.setErr("usage", orDash(code), "控制面拒了这次步变更")
	fmt.Fprintf(stderr, "%s: 主控拒绝步变更（http=%d）：%s\n", progName, status, strings.TrimSpace(body))
	return true, exitFail
}

// stepCheckVacuous —— 与 api 包同口径（CLI 侧自写一份，避免依赖内部包语义漂移时静默不一致）。
func stepCheckVacuous(cmd string) bool {
	c := strings.TrimSpace(cmd)
	if c == "" {
		return true
	}
	// `--json` 是仓里「可机判」的记号（与 ③ 的 hasFilter 同口径、与 ② 的 gap ls 口径一致）：
	// 带 --json 就不算恒真列举 —— 否则 `zerg gap ls --json` 这类明明可判的判据会被误杀。
	if strings.Contains(c, "--json") {
		return false
	}
	for _, assert := range []string{"grep -q", "grep -c", "grep ", "test -n", "test -z", "test -s", "test -f",
		"[ ", "-eq", "-ne", "-gt", "-lt", "$(", "wc ", "cmp "} {
		if strings.Contains(c, assert) {
			return false
		}
	}
	for _, v := range []string{"git diff", "git status", "git log", "git show", "ls "} {
		if strings.HasPrefix(c, v) {
			return true
		}
	}
	if strings.HasPrefix(c, "zerg ") && (strings.Contains(c, " show") ||
		strings.Contains(c, " ls") || strings.Contains(c, " steps") || strings.Contains(c, " status")) {
		return true
	}
	return false
}

// stepCheckBadTarget —— 与 api 包同口径：/tmp 下的具体文件不是验收对象（系统只写任务目录）。
func stepCheckBadTarget(cmd string) bool {
	return strings.Contains(strings.TrimSpace(cmd), "/tmp/")
}
