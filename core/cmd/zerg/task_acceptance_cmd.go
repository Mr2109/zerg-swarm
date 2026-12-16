package main

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// task_acceptance_cmd.go —— `zerg task acceptance set`（★ 2026-12-15 治本 #3）。
//
// 为什么：task 的 acceptance 判据写错了（例：`go test ./internal/cocoon` 但 cwd 是仓库根、
// go.mod 在 core/）⇒ 任务跑到验收必红、paused 死循环。此前只能删单/重置；
// 这个正门走控制面（主控内存是真相）改一条判据，带与提交面同口径的机检 + 包路径预检。
func cmdTaskAcceptanceSet(inv *invocation, stdout, stderr io.Writer) int {
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	if len(inv.args) == 0 {
		inv.setErr("usage", "missing_target", "缺任务 id")
		fmt.Fprintf(stderr, "%s: `task acceptance set` 要一个任务 id\n", progName)
		return exitUsage
	}
	id := strings.TrimSpace(inv.args[0])

	idxStr := strings.TrimSpace(inv.flagVal("--n"))
	idx, err := strconv.Atoi(idxStr)
	if idxStr == "" || err != nil || idx < 0 {
		inv.setErr("usage", "bad_index", "--n 要给非负整数")
		fmt.Fprintf(stderr, "%s: `--n` 给非负整数（0 起；=现有条数为追加）\n", progName)
		return exitUsage
	}
	cmd := strings.TrimSpace(inv.flagVal("--cmd"))
	if cmd == "" {
		inv.setErr("usage", "missing_cmd", "缺 --cmd")
		fmt.Fprintf(stderr, "%s: 缺 `--cmd` —— 要一条能真跑的判据命令\n", progName)
		return exitUsage
	}
	if rejected, why := stepCheckMachinesafeRejects(cmd); rejected {
		inv.setErr("usage", "acceptance_not_machine_readable", why)
		fmt.Fprintf(stderr, "%s: `--cmd` 不可机检：%s\n", progName, why)
		return exitUsage
	}

	if inv.dryRun {
		fmt.Fprintf(stdout, "[dry-run] 将改 %s 的 acceptance[%d] = %q\n", id, idx, cmd)
		return exitOK
	}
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

	q := url.Values{}
	q.Set("index", strconv.Itoa(idx))
	q.Set("cmd", cmd)
	path := "/api/tasks/" + url.PathEscape(id) + "/acceptance?" + q.Encode()
	status, body, perr := postJSON(newClient(), path, "")
	if perr != nil {
		var he *httpError
		if !asHTTP(perr, &he) {
			inv.setErr("blocked", "core_unreachable", perr.Error())
			fmt.Fprintf(stderr, "%s: 连不上主控：%v\n", progName, perr)
			return exitBlocked
		}
		status, body = he.status, he.body
	}
	if status == http.StatusOK {
		fmt.Fprintf(stdout, "zerg task acceptance set %s index=%d 已更新（控制面）：%s\n", id, idx, cmd)
		return exitOK
	}
	code := errorCodeOf(string(body))
	inv.setErr("usage", orDash(code), "主控拒了这次 acceptance 变更")
	fmt.Fprintf(stderr, "%s: 主控拒绝（http=%d）：%s\n", progName, status, strings.TrimSpace(string(body)))
	return exitFail
}
