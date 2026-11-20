package main

// gap_task_bridge.go —— 「缺口 → 任务」显式搭桥（★ 2026-11-19 Mr2109 拍板）。
//
// 病：`gap add` 只记账，缺口永远躺账上；今晚 5 笔缺口（须人拍拦截、done 不可改判、
// 对账造垃圾、retry 不可回队、对账口径）全都没变成任务，只能靠人记得。
//
// 治：两条命令 ——
//   · `gap submit <GAP id>… --slice-id <片>`：把指定缺口派成任务，回写关联（sidecar 账）；
//   · `gap open-tasks`：列出「已入账但还没有任务」的缺口，一眼看出漏派。
//
// ★ 刻意**不做全自动**：缺口里有「须人拍/信息不足」的，自动派会造垃圾任务
// （GAP-20261118-05 就是这么来的：对账把没有计划的目录造出 74 条任务）。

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

// gapTaskLink —— 缺口与任务的对账行（append-only JSONL）。
type gapTaskLink struct {
	GapID  string `json:"gap_id"`
	TaskID string `json:"task_id"`
	TS     string `json:"ts"`
}

func gapTaskLinkPath() string { return filepath.Join(stateDirOf(), "gap-tasks.jsonl") }

// readGapTaskLinks 读关联账 ⇒ gapID → taskID（后者覆盖前者：重派以最新一条为准）。
func readGapTaskLinks() map[string]string {
	out := map[string]string{}
	b, err := os.ReadFile(gapTaskLinkPath())
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var l gapTaskLink
		if json.Unmarshal([]byte(line), &l) != nil || l.GapID == "" {
			continue
		}
		out[l.GapID] = l.TaskID
	}
	return out
}

// appendGapTaskLink 追加一条关联（写失败只报错，不影响已派出去的任务）。
func appendGapTaskLink(gapID, taskID string) error {
	if err := os.MkdirAll(filepath.Dir(gapTaskLinkPath()), 0o755); err != nil {
		return err
	}
	line, _ := json.Marshal(gapTaskLink{GapID: gapID, TaskID: taskID, TS: time.Now().Format(time.RFC3339)})
	f, err := os.OpenFile(gapTaskLinkPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(line, '\n'))
	return err
}

// gapTaskDesc 由缺口记录生成任务描述（自包含：症状 + 手工复现 + 出处）。
func gapTaskDesc(g gapRecord) string {
	var b strings.Builder
	b.WriteString("【缺口转任务】" + strings.TrimSpace(g.Symptom) + "\n")
	if h := strings.TrimSpace(g.Handmade); h != "" && h != "n/a" {
		b.WriteString("\n手工复现：" + h + "\n")
	}
	if v := strings.TrimSpace(g.VerifyCmd); v != "" {
		b.WriteString("\n验收判据（原缺口账里的）：" + v + "\n")
	}
	b.WriteString("\n出处：" + g.ID)
	return b.String()
}

// cmdGapSubmitGuarded —— `gap submit <GAP id>… --slice-id <片> [--priority N]`（D2）。
func cmdGapSubmitGuarded(inv *invocation, stdout, stderr io.Writer) int {
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	ids := make([]string, 0, len(inv.args))
	for _, a := range inv.args {
		if s := strings.TrimSpace(a); s != "" {
			ids = append(ids, s)
		}
	}
	if len(ids) == 0 {
		inv.setErr("usage", "missing_target", "缺 GAP id")
		fmt.Fprintf(stderr, "%s: `gap submit` 要至少一个 GAP id（先 `%s gap ls --state 仍缺`）\n", progName, progName)
		return exitUsage
	}
	led, err := readGapLedger()
	if err != nil {
		inv.setErr("blocked", "gap_ledger_unreadable", err.Error())
		fmt.Fprintf(stderr, "%s: 缺口账读不到：%v\n", progName, err)
		return exitFail
	}
	byID := map[string]gapRecord{}
	for _, r := range led.Recs {
		byID[r.ID] = r
	}
	missing := []string{}
	for _, id := range ids {
		if _, ok := byID[id]; !ok {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		inv.setErr("usage", "gap_not_found", "缺口不在账上")
		fmt.Fprintf(stderr, "%s: 账里没有这些缺口：%s（✗ 不猜、不替代）\n", progName, strings.Join(missing, " "))
		return exitUsage
	}
	if inv.dryRun {
		fmt.Fprintln(stdout, schedPlanHeader)
		fmt.Fprintf(stdout, "  动作     : %s gap submit\n", progName)
		fmt.Fprintf(stdout, "  危险档   : %s（可逆 —— 派错了 `task cancel` 撤销；要 --yes）\n", dangerD2)
		fmt.Fprintf(stdout, "  目标     : %d 笔缺口 → 任务：%s\n", len(ids), strings.Join(ids, " → "))
		if inv.sliceID != "" {
			fmt.Fprintf(stdout, "  片       : %s\n", inv.sliceID)
		}
		fmt.Fprintln(stderr, "（--dry-run：只出计划件 · 零副作用 —— 未执行、未建任何任务）")
		return exitOK
	}
	if rc := guardedControlConfirmGate(inv, stderr, ids[0]); rc != exitOK {
		return rc
	}

	made, failed := 0, 0
	for _, id := range ids {
		body := map[string]any{"description": gapTaskDesc(byID[id])}
		if inv.sliceID != "" {
			body["slice_id"] = inv.sliceID
		}
		// 片挂板校验（slice_schema）：slice_id 给了就必须显式声明 acceptance（缺失 ≠ 显式空）。
		// 本命令原先不透传 ⇒ 任何带 --slice-id 的派活都会被 400 拒掉（池入队实测撞到）。
		if inv.acceptanceDeclared {
			body["acceptance"] = inv.acceptance
		}
		if inv.priority != "" {
			var p int
			if _, e := fmt.Sscanf(inv.priority, "%d", &p); e == nil {
				body["priority"] = p
			}
		}
		buf, _ := json.Marshal(body)
		status, resp, err := postJSON(newClient(), "/api/tasks", string(buf))
		if err != nil || status >= 400 {
			failed++
			fmt.Fprintf(stderr, "✗ %s 派活失败（http=%d）：%s\n", id, status, strings.TrimSpace(resp))
			continue
		}
		var out struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal([]byte(resp), &out)
		taskID := out.ID
		if taskID == "" {
			// 有些路径回 {"task":{...}} —— 再试一层
			var wrap struct {
				Task struct {
					ID string `json:"id"`
				} `json:"task"`
			}
			if json.Unmarshal([]byte(resp), &wrap) == nil {
				taskID = wrap.Task.ID
			}
		}
		if taskID == "" {
			failed++
			fmt.Fprintf(stderr, "✗ %s 派活后读不回转正的任务 id，响应：%s\n", id, strings.TrimSpace(resp))
			continue
		}
		if err := appendGapTaskLink(id, taskID); err != nil {
			fmt.Fprintf(stderr, "⚠ %s → %s 已派，但关联账写入失败：%v\n", id, taskID, err)
		}
		made++
		fmt.Fprintf(stdout, "✅ %s → %s（已入队）\n", id, taskID)
	}
	fmt.Fprintf(stdout, "派活：成功 %d / 失败 %d（关联账：%s）\n", made, failed, gapTaskLinkPath())
	if failed > 0 {
		return exitFail
	}
	return exitOK
}

// cmdGapOpenTasks —— `gap open-tasks`：列出「已入账但没有任务」的缺口（只读）。
func cmdGapOpenTasks(inv *invocation, stdout, stderr io.Writer) int {
	led, err := readGapLedger()
	if err != nil {
		inv.setErr("blocked", "gap_ledger_unreadable", err.Error())
		fmt.Fprintf(stderr, "%s: 缺口账读不到：%v\n", progName, err)
		return exitFail
	}
	links := readGapTaskLinks()
	type row struct{ id, state, symptom, task string }
	rows := []row{}
	for _, r := range led.Recs {
		state := strings.TrimSpace(r.State)
		// 只关心还没闭的：仍缺 / 已立项 / 已派 / 回归
		switch state {
		case "仍缺", "已立项", "已派", "回归":
		default:
			continue
		}
		rows = append(rows, row{id: r.ID, state: state, symptom: strings.TrimSpace(r.Symptom), task: links[r.ID]})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].id < rows[j].id })
	unfiled := 0
	fmt.Fprintln(stdout, "gap_id\tstate\ttask_id\tsymptom")
	for _, r := range rows {
		task := r.task
		if task == "" {
			task = "-"
			unfiled++
		}
		sym := r.symptom
		if n := len([]rune(sym)); n > 60 {
			sym = string([]rune(sym)[:60])
		}
		fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", r.id, r.state, task, sym)
	}
	fmt.Fprintf(stdout, "未闭 %d 笔 · 其中**没有任务** %d 笔（`gap submit <id>… --slice-id <片> --yes` 派活）\n", len(rows), unfiled)
	return exitOK
}
