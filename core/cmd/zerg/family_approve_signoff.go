// family_approve_signoff.go —— `zerg approve signoff` / `zerg approve waiver`（D2 写面 · 两张只增账）。
//
// 口径（add-only · 两件各一格）：
//
//	· `approve signoff <任务ID>` —— **人签核**：人对某条任务/交付件的验收签字，落
//	  `<状态目录>/signoffs/ledger.jsonl`（追加只写；同任务 + 同签核人 + 同范围 = 幂等复用，不写第二行）。
//	· `approve waiver <判据名>` —— **判据豁免**：带理由 + 到期（`--reason` / `--ttl` 缺一不签）落
//	  `<状态目录>/waivers/ledger.jsonl`（追加只写；同名未到期 ⇒ 冲突退 14，不覆盖旧账）。
//
// 档位：两条都是 D2（写面 = 状态目录里的账，不碰仓内件、不整机）⇒
//
//	`--dry-run` 只出计划件（零写入 · 退 0）；不给 `--yes` 只出计划、一个字节不落（fail-closed · 退 2）。
//
// 只读优先：不带目标 = **只读**列账（0 写入 · 退 0）；带目标才走写面。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

var approveSignoffFields = []string{"task_id", "approver", "signed_at", "scope", "note", "state", "path"}
var approveWaiverFields = []string{"judge", "approver", "reason", "scope", "granted_at", "ttl", "expires_at", "expired", "state", "path"}

// approveSignoffLedger / approveWaiverLedger —— 两张账的落点（状态目录，仓外）。
func approveSignoffLedger() string { return filepath.Join(stateDirOf(), "signoffs", "ledger.jsonl") }
func approveWaiverLedger() string  { return filepath.Join(stateDirOf(), "waivers", "ledger.jsonl") }

type approveSignoffRec struct {
	TaskID   string `json:"task_id"`
	Approver string `json:"approver"`
	SignedAt string `json:"signed_at"`
	Scope    string `json:"scope"`
	Note     string `json:"note"`
	Kind     string `json:"kind"`
}

type approveWaiverRec struct {
	Judge     string `json:"judge"`
	Approver  string `json:"approver"`
	Reason    string `json:"reason"`
	Scope     string `json:"scope"`
	GrantedAt string `json:"granted_at"`
	TTL       string `json:"ttl"`
	ExpiresAt string `json:"expires_at"`
	Kind      string `json:"kind"`
}

// approveLedgerAppend —— 追加一行（建目录 · 追加 · fsync）；除这一处外写面无第二落点。
func approveLedgerAppend(path string, rec any) error {
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(append(b, '\n')); err != nil {
		return err
	}
	return f.Sync()
}

// approveSignoffExists —— 只读：读账判「这条任务 + 这位签核人 + 这个范围」是否已签。
func approveSignoffExists(path, taskID, approver, scope string) (approveSignoffRec, bool) {
	var hit approveSignoffRec
	b, err := os.ReadFile(path)
	if err != nil {
		return hit, false
	}
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var rec approveSignoffRec
		if json.Unmarshal([]byte(ln), &rec) != nil {
			continue
		}
		if rec.TaskID == taskID && rec.Approver == approver && rec.Scope == scope {
			hit = rec
		}
	}
	return hit, hit.TaskID != ""
}

// approveWaiverActive —— 只读：读账判「同判据是否已有未到期豁免」，有则回它（冲突不覆盖）。
func approveWaiverActive(path, judge string, now time.Time) (approveWaiverRec, bool) {
	var hit approveWaiverRec
	found := false
	b, err := os.ReadFile(path)
	if err != nil {
		return hit, false
	}
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var rec approveWaiverRec
		if json.Unmarshal([]byte(ln), &rec) != nil {
			continue
		}
		if rec.Judge != judge {
			continue
		}
		t, err := time.Parse(time.RFC3339, rec.ExpiresAt)
		if err != nil || !t.After(now) {
			continue
		}
		hit, found = rec, true // 账是追加只写 ⇒ 取最后一条未到期的（最新口径）
	}
	return hit, found
}

// approveSignoffPlan —— 计划件（零副作用）；只写 stdout，不动盘面。
func approveSignoffPlan(stdout io.Writer, taskID, approver, scope, note, path string, dry bool) {
	mode := "缺 --yes ⇒ 只出计划（fail-closed · 一个字节不落）"
	if dry {
		mode = "--dry-run ⇒ 只出计划（零写入）"
	}
	fmt.Fprintf(stdout, "计划件 —— approve signoff %s\n", taskID)
	fmt.Fprintf(stdout, "  模式   : %s\n", mode)
	fmt.Fprintf(stdout, "  签核人 : %s\n", approver)
	fmt.Fprintf(stdout, "  范围   : %s\n", scope)
	fmt.Fprintf(stdout, "  理由   : %s\n", note)
	fmt.Fprintf(stdout, "  落点   : %s\n", path)
}

func cmdApproveSignoff(inv *invocation, stdout, stderr io.Writer) int {
	// 字段面先判（与 `approve ls` 同口径）：未知字段 ⇒ 2，不在空账时悄悄放行。
	if inv.jsonGiven && len(inv.fields) > 0 {
		if bad := approveBadField(inv.path, inv.fields); bad != "" {
			inv.setErr("usage", "json_field_unknown:"+bad, fmt.Sprintf("未知字段 %q", bad))
			return reportBadField(stderr, inv.path, bad)
		}
	}
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}

	// 只读面：不带目标 = 列已有签核账（0 写入）。
	if len(inv.args) == 0 {
		rows, err := approveSignoffRows()
		if err != nil {
			inv.setErr("blocked", "signoff_ledger_unreadable", err.Error())
			fmt.Fprintf(stderr, "%s: 读不了签核账 %s：%v ⇒ 不给结论（退码 8）\n", progName, approveSignoffLedger(), err)
			return exitBlocked
		}
		return listCmd(inv, stdout, stderr, approveSignoffFields, rows)
	}
	if len(inv.args) > 1 {
		inv.setErr("usage", "too_many_args", "只收一枚任务ID")
		fmt.Fprintf(stderr, "%s: `approve signoff` 只收一枚任务ID，多给了 %d 枚\n", progName, len(inv.args)-1)
		return exitUsage
	}

	taskID := strings.TrimSpace(inv.args[0])
	by := strings.TrimSpace(inv.flagVal("--by"))
	note := strings.TrimSpace(inv.flagVal("--note"))
	scope := strings.TrimSpace(inv.flagVal("--scope"))
	if scope == "" {
		scope = "任务验收"
	}
	// 任务ID 形态只读校验：任务队列 id 一律 `task-<数字>`；不对 ⇒ 2（不猜、不写）。
	if !strings.HasPrefix(taskID, "task-") {
		inv.setErr("usage", "bad_task_id", "任务ID 形态不对（应为 task-<数字>）")
		fmt.Fprintf(stderr, "%s: 任务ID %q 形态不对（队列 id 一律 `task-<数字>`；先 `%s task ls`）\n", progName, taskID, progName)
		return exitUsage
	}
	missing := []string{}
	if by == "" {
		missing = append(missing, "--by <人名>")
	}
	if note == "" {
		missing = append(missing, "--note <理由>")
	}
	if len(missing) > 0 {
		inv.setErr("usage", "missing_required", "缺必填旗标："+strings.Join(missing, " · "))
		fmt.Fprintf(stderr, "%s: `approve signoff` 缺必填旗标：%s（人签必须留名与理由）\n", progName, strings.Join(missing, " · "))
		return exitUsage
	}

	path := approveSignoffLedger()
	if inv.dryRun {
		approveSignoffPlan(stdout, taskID, by, scope, note, path, true)
		return exitOK
	}
	if rc := writeGuardYes(inv, stderr); rc != exitOK {
		// 缺 --yes ⇒ 计划件走 stderr（stdout 零字节）：人看得到要签什么，机器面拿不到「已签」的假信号。
		approveSignoffPlan(stderr, taskID, by, scope, note, path, false)
		return rc
	}
	// 只读先判幂等：已签 ⇒ 不再写第二行（重跑 changed=false）。
	if old, ok := approveSignoffExists(path, taskID, by, scope); ok {
		row := map[string]string{"task_id": taskID, "approver": by, "signed_at": old.SignedAt, "scope": scope, "note": old.Note, "state": "已签核（幂等复用）", "path": path}
		return emitApproveSignoffRow(inv, stdout, stderr, row)
	}
	now := time.Now().Format(time.RFC3339)
	rec := approveSignoffRec{TaskID: taskID, Approver: by, SignedAt: now, Scope: scope, Note: note, Kind: "signoff"}
	if err := approveLedgerAppend(path, rec); err != nil {
		inv.setErr("failed", "signoff_write_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 签核账写不进去 %s：%v（退码 1）\n", progName, path, err)
		return exitFail
	}
	row := map[string]string{"task_id": taskID, "approver": by, "signed_at": now, "scope": scope, "note": note, "state": "已签核", "path": path}
	return emitApproveSignoffRow(inv, stdout, stderr, row)
}

func cmdApproveWaiver(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) > 0 {
		if bad := approveBadField(inv.path, inv.fields); bad != "" {
			inv.setErr("usage", "json_field_unknown:"+bad, fmt.Sprintf("未知字段 %q", bad))
			return reportBadField(stderr, inv.path, bad)
		}
	}
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}

	// 只读面：不带目标 = 列豁免账（含到期判定 · 0 写入）。
	if len(inv.args) == 0 {
		rows, err := approveWaiverRows()
		if err != nil {
			inv.setErr("blocked", "waiver_ledger_unreadable", err.Error())
			fmt.Fprintf(stderr, "%s: 读不了豁免账 %s：%v ⇒ 不给结论（退码 8）\n", progName, approveWaiverLedger(), err)
			return exitBlocked
		}
		return listCmd(inv, stdout, stderr, approveWaiverFields, rows)
	}
	if len(inv.args) > 1 {
		inv.setErr("usage", "too_many_args", "只收一枚判据名")
		fmt.Fprintf(stderr, "%s: `approve waiver` 只收一枚判据名，多给了 %d 枚\n", progName, len(inv.args)-1)
		return exitUsage
	}

	judge := strings.TrimSpace(inv.args[0])
	if judge == "" || strings.ContainsAny(judge, "/\\ \t") {
		inv.setErr("usage", "bad_judge_name", "判据名不能为空、不能带路径分隔符/空白")
		fmt.Fprintf(stderr, "%s: 判据名 %q 不合法（不能为空、不能带路径分隔符/空白）\n", progName, judge)
		return exitUsage
	}
	by := strings.TrimSpace(inv.flagVal("--by"))
	reason := strings.TrimSpace(inv.flagVal("--reason"))
	scope := strings.TrimSpace(inv.flagVal("--scope"))
	if scope == "" {
		scope = "判据放行"
	}
	ttl, ttlGiven, err := approveTTLOf(inv)
	missing := []string{}
	if by == "" {
		missing = append(missing, "--by <人名>")
	}
	if reason == "" {
		missing = append(missing, "--reason <理由>")
	}
	if !ttlGiven {
		missing = append(missing, "--ttl <时长>")
	}
	if len(missing) > 0 {
		inv.setErr("usage", "missing_required", "缺必填旗标："+strings.Join(missing, " · "))
		fmt.Fprintf(stderr, "%s: `approve waiver` 缺必填旗标：%s（豁免必须留人、留理由、留到期）\n", progName, strings.Join(missing, " · "))
		return exitUsage
	}
	if err != nil {
		inv.setErr("usage", "bad_ttl", err.Error())
		fmt.Fprintf(stderr, "%s: %v\n", progName, err)
		return exitUsage
	}

	path := approveWaiverLedger()
	now := time.Now()
	expires := now.Add(ttl)
	// 冲突面：同判据已有未到期豁免 ⇒ 14（不覆盖旧账；要改先等到期或换判据）。
	if old, ok := approveWaiverActive(path, judge, now); ok {
		inv.setErr("conflict", "waiver_already_active:"+judge, "同判据已有未到期豁免")
		fmt.Fprintf(stderr, "%s: 判据 %q 已有未到期豁免（%s 到期 · 签核人 %s · 账 %s）⇒ 不覆盖旧账（退码 14）\n",
			progName, judge, old.ExpiresAt, old.Approver, path)
		return exitConflict
	}
	if inv.dryRun {
		approveWaiverPlan(stdout, judge, by, scope, reason, ttl.String(), now.Format(time.RFC3339), expires.Format(time.RFC3339), path, true)
		return exitOK
	}
	if rc := writeGuardYes(inv, stderr); rc != exitOK {
		// 缺 --yes ⇒ 计划件走 stderr（stdout 零字节）。
		approveWaiverPlan(stderr, judge, by, scope, reason, ttl.String(), now.Format(time.RFC3339), expires.Format(time.RFC3339), path, false)
		return rc
	}
	rec := approveWaiverRec{Judge: judge, Approver: by, Reason: reason, Scope: scope,
		GrantedAt: now.Format(time.RFC3339), TTL: ttl.String(), ExpiresAt: expires.Format(time.RFC3339), Kind: "waiver"}
	if err := approveLedgerAppend(path, rec); err != nil {
		inv.setErr("failed", "waiver_write_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 豁免账写不进去 %s：%v（退码 1）\n", progName, path, err)
		return exitFail
	}
	row := map[string]string{"judge": judge, "approver": by, "reason": reason, "scope": scope,
		"granted_at": rec.GrantedAt, "ttl": rec.TTL, "expires_at": rec.ExpiresAt, "expired": "false", "state": "已登记", "path": path}
	return emitApproveWaiverRow(inv, stdout, stderr, row)
}

func approveWaiverPlan(stdout io.Writer, judge, by, scope, reason, ttl, grantedAt, expiresAt, path string, dry bool) {
	mode := "缺 --yes ⇒ 只出计划（fail-closed · 一个字节不落）"
	if dry {
		mode = "--dry-run ⇒ 只出计划（零写入）"
	}
	fmt.Fprintf(stdout, "计划件 —— approve waiver %s\n", judge)
	fmt.Fprintf(stdout, "  模式   : %s\n", mode)
	fmt.Fprintf(stdout, "  签核人 : %s\n", by)
	fmt.Fprintf(stdout, "  范围   : %s\n", scope)
	fmt.Fprintf(stdout, "  理由   : %s\n", reason)
	fmt.Fprintf(stdout, "  时长   : %s\n", ttl)
	fmt.Fprintf(stdout, "  起算   : %s\n", grantedAt)
	fmt.Fprintf(stdout, "  到期   : %s\n", expiresAt)
	fmt.Fprintf(stdout, "  落点   : %s\n", path)
}

func emitApproveSignoffRow(inv *invocation, stdout, stderr io.Writer, row map[string]string) int {
	if inv.jsonGiven {
		return selectJSON(stdout, stderr, inv, inv.path, approveSignoffFields, row)
	}
	fmt.Fprintf(stdout, "%s  %s\n  签核人 : %s\n  签核于 : %s\n  范围   : %s\n  理由   : %s\n  落点   : %s\n",
		row["state"], row["task_id"], row["approver"], row["signed_at"], row["scope"], row["note"], row["path"])
	return exitOK
}

func emitApproveWaiverRow(inv *invocation, stdout, stderr io.Writer, row map[string]string) int {
	if inv.jsonGiven {
		return selectJSON(stdout, stderr, inv, inv.path, approveWaiverFields, row)
	}
	fmt.Fprintf(stdout, "%s  %s\n  签核人 : %s\n  范围   : %s\n  理由   : %s\n  时长   : %s\n  到期   : %s\n  落点   : %s\n",
		row["state"], row["judge"], row["approver"], row["scope"], row["reason"], row["ttl"], row["expires_at"], row["path"])
	return exitOK
}

// approveSignoffRows / approveWaiverRows —— 只读列账（坏行跳过，不猜、不写）。
func approveSignoffRows() ([]map[string]string, error) {
	path := approveSignoffLedger()
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []map[string]string{}, nil
		}
		return nil, err
	}
	rows := []map[string]string{}
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var rec approveSignoffRec
		if json.Unmarshal([]byte(ln), &rec) != nil {
			continue
		}
		rows = append(rows, map[string]string{"task_id": rec.TaskID, "approver": rec.Approver, "signed_at": rec.SignedAt,
			"scope": rec.Scope, "note": rec.Note, "state": "已签核", "path": path})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i]["signed_at"] > rows[j]["signed_at"] })
	return rows, nil
}

func approveWaiverRows() ([]map[string]string, error) {
	path := approveWaiverLedger()
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []map[string]string{}, nil
		}
		return nil, err
	}
	now := time.Now()
	latest := map[string]map[string]string{}
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var rec approveWaiverRec
		if json.Unmarshal([]byte(ln), &rec) != nil {
			continue
		}
		expired := "false"
		if t, err := time.Parse(time.RFC3339, rec.ExpiresAt); err != nil || !t.After(now) {
			expired = "true"
		}
		latest[rec.Judge] = map[string]string{"judge": rec.Judge, "approver": rec.Approver, "reason": rec.Reason,
			"scope": rec.Scope, "granted_at": rec.GrantedAt, "ttl": rec.TTL, "expires_at": rec.ExpiresAt,
			"expired": expired, "state": "有效", "path": path}
		if expired == "true" {
			latest[rec.Judge]["state"] = "已到期"
		}
	}
	rows := make([]map[string]string, 0, len(latest))
	for _, r := range latest {
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i]["judge"] < rows[j]["judge"] })
	return rows, nil
}
