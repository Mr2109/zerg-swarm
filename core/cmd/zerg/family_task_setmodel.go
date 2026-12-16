package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
)

// cmdTaskSetModelGuarded —— `zerg task set-model <id> --model <名>` 的唯一执行门（D2）。
// GAP-20261206-04（Mr2109 2026-12-06）：队列要改口 2 路 qwen4 + 2 路 qwen38，而 task 族没有改模型的动作
// ⇒ 转发主控 `POST /api/tasks/{id}/model?model=<名>`（主控内存=唯一真相，与 task priority 同一条写路径）。
func cmdTaskSetModelGuarded(inv *invocation, stdout, stderr io.Writer) int {
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	if len(inv.args) < 1 || strings.TrimSpace(inv.args[0]) == "" {
		inv.setErr("usage", "missing_target", "缺任务 id")
		fmt.Fprintf(stderr, "%s: `task set-model` 要一个任务 id（先 `%s task ls`）⇒ 退码 2\n", progName, progName)
		return exitUsage
	}
	id := strings.TrimSpace(inv.args[0])
	model := strings.TrimSpace(inv.modelWant)
	if model == "" {
		inv.setErr("usage", "missing_flag", "缺 --model <名>")
		fmt.Fprintf(stderr, "%s: `task set-model` 要 `--model <名>`（例：qwen4-35b / qwen38-strata-iq2xs）⇒ 退码 2\n", progName)
		return exitUsage
	}
	path := "/api/tasks/" + url.PathEscape(id) + "/model?model=" + url.QueryEscape(model)
	if inv.dryRun {
		fmt.Fprintln(stdout, schedPlanHeader)
		fmt.Fprintf(stdout, "  动作     : %s task set-model\n", progName)
		fmt.Fprintf(stdout, "  危险档   : %s（有影响但可逆 —— 改回原模型即回原态；要 --yes）\n", dangerD2)
		fmt.Fprintf(stdout, "  目标     : 任务 %s → 模型 %s\n", id, model)
		fmt.Fprintf(stdout, "  请求     : POST %s%s\n", newClient().base, path)
		fmt.Fprintf(stdout, "  它会动   : 这条任务下次派发用的模型（在跑的只影响下次派发）\n")
		fmt.Fprintf(stdout, "  授权判据 : 真跑要 `--yes`（%s 档）—— 干跑与真跑**同一张表**：缺它 ⇒ 退码 2（不执行）\n", dangerD2)
		fmt.Fprintln(stderr, "（--dry-run：只出计划件 · 零副作用 —— 未执行、未改任何状态）")
		return exitOK
	}
	if rc := guardedControlConfirmGate(inv, stderr, id); rc != exitOK {
		return rc
	}
	status, respBody, err := postJSON(newClient(), path, "")
	if err != nil {
		kind, detail := "unreachable", "dial_failed"
		if he, ok := err.(*httpError); ok {
			status, respBody = he.status, he.body
			kind, detail = "upstream_error", fmt.Sprintf("http_%d", status)
			if status == 401 || status == 403 {
				kind, detail = "unauthenticated", fmt.Sprintf("http_%d", status)
			} else if code := errorCodeOf(respBody); code != "" {
				detail = code
				switch code {
				case "MISSING_MODEL", "TASK_MODEL_FAILED":
					kind = "usage" // 目标不在 / 值非法 / 已终态 ⇒ 用法错 2
				}
			}
		}
		inv.setErr(kind, detail, fmt.Sprintf("控制面 %s 拒了这次请求", path))
		fmt.Fprintf(stderr, "%s: POST %s%s ⇒ %v\n", progName, newClient().base, path, err)
		fmt.Fprintf(stderr, "主控原样响应: %s\n", strings.TrimSpace(respBody))
		fmt.Fprintf(stderr, "error.kind=%s · detail=%s · retryable=%t · remedy=%s\n",
			kind, orDash(detail), retryableOf(kind), remedyOf(kind))
		return codeOfKind(kind)
	}
	var resp jsonObj
	if jerr := json.Unmarshal([]byte(respBody), &resp); jerr != nil {
		inv.setErr("upstream_error", "bad_task_model_payload", jerr.Error())
		fmt.Fprintf(stderr, "%s: 主控回了 2xx 但响应体不是对象 ⇒ 不给结论（退码 1）\n", progName)
		return exitFail
	}
	want := []string{"task_id", "model", "ok"}
	row := map[string]string{}
	keys := []string{}
	for _, k := range want {
		if _, ok := resp[k]; ok {
			keys = append(keys, k)
			row[k] = cell(resp[k])
		}
	}
	if len(keys) == 0 {
		inv.setErr("blocked", "unexpected_payload", "载荷里没有期望的键（不给结论）")
		fmt.Fprintf(stderr, "%s: %s 的载荷里没有期望的键（%v）⇒ 不给结论（退码 8）\n", progName, path, want)
		return exitBlocked
	}
	ch := true
	inv.changed = &ch
	return listCmd(inv, stdout, stderr, keys, []map[string]string{row})
}
