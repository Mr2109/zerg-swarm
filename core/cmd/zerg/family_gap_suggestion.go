// family_gap_suggestion.go —— 建议闭环（T59 · 2026-11-06）：池行七格 + `dispatch` + `sync`。
//
// 设计出处（唯一真源）：`<状态目录>/建议闭环-设计-20261106.md`（已拍 · 「实施前校正」节）。
// 本件只做三件：
//
//	① 池行补七格 `want/why/anchor/seen/merged_into/task_id/close_evidence`
//	   （老行没有这些键 ⇒ 读出来是空值、**不迁移**；✗ 不重写老行的字节）；
//	② 新增 `gap idea dispatch <cid> --slice-id <片>`：生成一条 task（`submitter_ref=cid`），
//	   池行置 `status=dispatched` + 记 `task_id`；task 提交失败 ⇒ rc≠0 且池行**一个字节不动**；
//	③ 新增 `gap idea sync [<cid>|--all]`：现读 task 状态回写池行（`done` ⇒ 池行 `done` + `close_evidence`）；
//	   读不到 task ⇒ rc=8 且池行不改。
//
// 硬边界：✗ 不新增 `close`/`triage`（`discard` 已覆盖）；✗ 不动 `promote`/`sweep` 语义。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	// gapSuggestFPVersion —— 指纹域前缀（设计稿 §4 逐字：`zerg-suggestion/v1`）。
	gapSuggestFPVersion = "zerg-suggestion/v1"
	// gapWantCapRunes / gapWhyCapRunes —— 两个文本格的上限（设计稿 §1「want ≤120 · why ≤200」）。
	gapWantCapRunes = 120
	gapWhyCapRunes  = 200
	// gapSyncReadCmd —— `close_evidence.cmd` 的前缀（读面，不收自述）：真跑时后面接 `<task_id>`。
	// 按 id 读（`task show`）而不是列表面：列表带窗口上限，老任务在列表里查不到 ⇒ 假 rc=8。
	gapSyncReadCmd = "zerg task show"
)

// gapIdeaDispatchFields / gapIdeaSyncFields —— 两个新动作的 `--json` 可取字段（登记面）。
var gapIdeaDispatchFields = []string{"cid", "source", "status", "task_id", "slice_id", "pool_total", "inserted"}

var gapIdeaSyncFields = []string{"cid", "status", "task_id", "task_status", "updated", "would", "pool_total"}

// ---- 指纹（设计稿 §4：norm 六步 ⇒ 同句异写落同一个 fp）------------------------------

// gapSuggestStripPrefix —— 去「建议N：」前缀（`建议3：`/`建议 3 、` 都算）。
func gapSuggestStripPrefix(s string) string {
	t := strings.TrimSpace(s)
	if !strings.HasPrefix(t, "建议") {
		return t
	}
	r := []rune(t)
	i := 2 // 跳过「建议」
	for i < len(r) && unicode.IsSpace(r[i]) {
		i++
	}
	j := i
	for j < len(r) && unicode.IsDigit(r[j]) { // unicode.IsDigit 收全角数字 １-９
		j++
	}
	if j == i {
		return t
	}
	for j < len(r) && unicode.IsSpace(r[j]) {
		j++
	}
	if j < len(r) && strings.ContainsRune("：:、.．,，", r[j]) {
		j++
	}
	return strings.TrimSpace(string(r[j:]))
}

// gapSuggestionNorm —— 归一六步：去前缀 → 全角转半角 → 空白折叠 → 去尾部标点 → ASCII 小写 → 去至多 3 个虚词。
func gapSuggestionNorm(s string) string {
	r := []rune(gapSuggestStripPrefix(s))
	for i, c := range r {
		switch {
		case c == 0x3000: // 全角空格
			r[i] = ' '
		case c >= 0xFF01 && c <= 0xFF5E: // 全角 ASCII 区
			r[i] = c - 0xFEE0
		}
	}
	var b strings.Builder
	pendingSpace := false
	for _, c := range r {
		if unicode.IsSpace(c) {
			pendingSpace = b.Len() > 0
			continue
		}
		if pendingSpace {
			b.WriteByte(' ')
			pendingSpace = false
		}
		b.WriteRune(c)
	}
	out := strings.TrimSpace(b.String())
	// 去尾部标点（最多削 3 层；语气尾巴「…」「~」也算标点）。
	for i := 0; i < 3; i++ {
		t := strings.TrimRight(out, ".,;:!?~、。，；：！？…．·")
		t = strings.TrimSpace(t)
		if t == out {
			break
		}
		out = t
	}
	// ASCII 小写（只动 A-Z：设计稿写的是 ASCII 小写，✗ 不碰非 ASCII 的大小写语义）。
	var lb strings.Builder
	for _, c := range out {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		lb.WriteRune(c)
	}
	out = lb.String()
	// 去至多 3 个虚词（全句合计 3 个上限）。
	left := 3
	for _, w := range []string{"建议", "最好", "可以"} {
		if left == 0 {
			break
		}
		n := strings.Count(out, w)
		if n > left {
			n = left
		}
		if n > 0 {
			out = strings.Replace(out, w, "", n)
			left -= n
		}
	}
	return strings.TrimSpace(out)
}

// gapSuggestionFP —— `fp = sha256("zerg-suggestion/v1\0"+norm(want)+"\0"+anchor)[:16]`（逐字）。
func gapSuggestionFP(want, anchor string) string {
	payload := gapSuggestFPVersion + "\x00" + gapSuggestionNorm(want) + "\x00" + strings.TrimSpace(anchor)
	return shortSHA(sha256Of([]byte(payload)))
}

// gapSeenVal / gapSeenNext —— `seen` 的老行兼容：没有这一格 ⇒ 读作 0 / 下一次命中记 2（老行按「已见 1 次」算）。
func gapSeenVal(c gapCandidate) int {
	if c.Seen == nil {
		return 0
	}
	return *c.Seen
}

func gapSeenNext(c gapCandidate) int {
	if c.Seen == nil {
		return 2
	}
	return *c.Seen + 1
}

// gapCloseEvidenceText —— `close_evidence` 在 `--json` 面的投影（一行 `cmd=… rc=… sha16=…`；
// 没有这一格的老行 ⇒ 空串）。
func gapCloseEvidenceText(e *gapCloseEvidence) string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("cmd=%s rc=%d sha16=%s", e.Cmd, e.RC, e.SHA16)
}

// gapTaskRow —— `GET /api/tasks` 的一格（本面只取四格）。
type gapTaskRow struct {
	ID           string `json:"id"`
	Status       string `json:"status"`
	SubmitterRef string `json:"submitter_ref"`
	SliceID      string `json:"slice_id"`
}

type gapTasksResp struct {
	Items []gapTaskRow `json:"items"`
}

// gapReadTask —— 现读**一条**任务（`GET /api/tasks/<id>`）。
//
// 为什么不用列表面（`GET /api/tasks`）：列表带窗口上限（现读 469 条 · 单次回包只看得到最新一截），
// 按 `task_id` 在列表里找 ⇒ 老任务必然「读不到」，把「主控好好的」误报成 rc=8。
// 逐条按 id 精确读 ⇒ 与 `zerg task show` 同一读面，不受窗口影响。
//
// 「读不到」= 打不到 / http≥400（含 404）/ 解不开 / 空对象 —— 一律交回调用方落 **8**，✗ 不当「没完成」。
func gapReadTask(id string) (gapTaskRow, string, error) {
	if strings.TrimSpace(id) == "" {
		return gapTaskRow{}, "", fmt.Errorf("池行没有 task_id ⇒ 无从按 id 读")
	}
	path := "/api/tasks/" + url.PathEscape(id)
	status, body, err := sendJSON(newClient(), http.MethodGet, path, "")
	if err != nil {
		return gapTaskRow{}, "", fmt.Errorf("GET %s 失败：%v", path, err)
	}
	if status >= 400 {
		return gapTaskRow{}, "", fmt.Errorf("GET %s 返回 http_%d：%s", path, status, firstLine(strings.TrimSpace(body)))
	}
	var t gapTaskRow
	if uerr := json.Unmarshal([]byte(body), &t); uerr != nil {
		return gapTaskRow{}, "", fmt.Errorf("GET %s 响应解不开：%v", path, uerr)
	}
	if t.ID == "" && t.Status == "" {
		return gapTaskRow{}, "", fmt.Errorf("GET %s 回了空对象", path)
	}
	if t.ID == "" {
		t.ID = id
	}
	return t, sha256Of([]byte(body)), nil
}

// gapTaskMatch —— 先按 `task_id` 精确对；对不上再按 `submitter_ref == cid`（dispatch 写的那一格）。
func gapTaskMatch(tasks []gapTaskRow, c gapCandidate) (gapTaskRow, bool) {
	if c.TaskID != "" {
		for _, t := range tasks {
			if t.ID == c.TaskID {
				return t, true
			}
		}
	}
	for _, t := range tasks {
		if t.SubmitterRef != "" && t.SubmitterRef == c.CID {
			return t, true
		}
	}
	return gapTaskRow{}, false
}

// cmdGapIdeaDispatch —— `zerg gap idea dispatch <cid> --slice-id <片>`：建议 ⇒ 一条 task。
//
// 顺序纪律（同族）：用法面 → D2 确认档 → 读池 → 目标 → API → 池写。
func cmdGapIdeaDispatch(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		inv.setErr("usage", "json_fields_required", "--json 不给字段")
		fmt.Fprintf(stderr, "%s: `--json` 要给逗号分隔的字段（本族口径 = 用法错 2）\n", progName)
		fmt.Fprintf(stderr, "可选字段: %s\n", strings.Join(gapIdeaDispatchFields, ","))
		return exitUsage
	}
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	if _, rc := gapIdeaArityOne(inv, stderr, "dispatch"); rc != exitOK {
		return rc
	}
	slice := strings.TrimSpace(inv.sliceID) // `--slice-id` 是动作面旗标 ⇒ 落在 inv.sliceID（✗ kv）
	if slice == "" {
		inv.setErr("usage", "slice_id_required", "缺 --slice-id")
		fmt.Fprintf(stderr, "%s: `gap idea dispatch` 要给 `--slice-id <片>` —— 建 task 时声明了片字段就必须带 id（缺 ⇒ 服务端 SLICE_MISSING_ID）\n", progName)
		fmt.Fprintf(stderr, "  例   : zerg gap idea dispatch %s --slice-id 建议闭环 --yes\n", "<cid>")
		return exitUsage
	}
	if !inv.dryRun && !inv.yes {
		inv.setErr("usage", "yes_required", "缺 --yes")
		fmt.Fprintf(stderr, "%s: 缺 `--yes`（D2 档 · 本族写面口径）—— 池件一个字节不写\n", progName)
		fmt.Fprintf(stderr, "  将做     : POST /api/tasks（submitter_ref=<cid> · slice_id=%s）⇒ 池行 status=dispatched + task_id\n", slice)
		fmt.Fprintf(stderr, "  未执行   : 缺 `--yes` ⇒ 不执行（fail-closed：从不提问）\n")
		return exitUsage
	}
	pb, rc, ok := gapReadPoolOrDie(inv, stderr)
	if !ok {
		return rc
	}
	idx, rc := gapIdeaCandBy(inv, pb, stderr, "dispatch")
	if rc != exitOK {
		return rc
	}
	c := pb.Cands[idx]
	// 已派过：幂等回读（不重复建 task）。
	if c.Status == "dispatched" && c.TaskID != "" {
		if inv.jsonGiven {
			return selectJSON(stdout, stderr, inv, inv.path, inv.fields, map[string]string{
				"cid": c.CID, "source": c.Source, "status": c.Status, "task_id": c.TaskID,
				"slice_id": slice, "pool_total": strconv.Itoa(len(pb.Cands)), "inserted": "false",
			})
		}
		fmt.Fprintf(stdout, "已派过 %s ⇒ task %s（池行 status=dispatched · 幂等：不再建第二条）\n", c.CID, c.TaskID)
		return exitOK
	}
	if c.Status != "pending" {
		inv.setErr("usage", "cand_not_pending", "当前 status 不是 pending")
		fmt.Fprintf(stderr, "%s: %s 当前 status = %s ⇒ **只 `pending` 可派活**（拒收 · 用法错 2）\n", progName, c.CID, c.Status)
		fmt.Fprintf(stderr, "  `status` 闭集：%s\n", gapClosedText(gapIdeaStatusClosed))
		return exitUsage
	}
	// ★ 2026-11-24（意见→任务 · 三阶证据闸）：只有核证为 `verified` 的条目才许派活。
	//   无 verdict（从未核过）/ `unsubstantiated` / `undetermined` 一律拒 —— 假意见不许直接变任务。
	//   越闸唯一路子 = `--force`（人签档，写 `idea_audit.jsonl` 留痕）。
	if c.Verdict != "verified" {
		if !inv.force {
			inv.setErr("usage", "not_verified", "条目未经核证为属实")
			fmt.Fprintf(stderr, "%s: %s 的核证结论 = %q ⇒ **只有 `verified` 可派活**（拒收 · 用法错 2 · 任务队列零新增）\n", progName, c.CID, c.Verdict)
			fmt.Fprintf(stderr, "  下一步 : zerg gap idea apply %s --verdict <verified|unsubstantiated|undetermined> --evidence 'E2:<命令>:<rc>:<读数>' --yes\n", c.CID)
			fmt.Fprintf(stderr, "  越闸   : 加 `--force`（人签档 · 留痕 `idea_audit.jsonl`）\n")
			return exitUsage
		}
		if aerr := gapIdeaAuditForce(c.CID, slice); aerr != nil {
			inv.setErr("blocked", "audit_unwritable", aerr.Error())
			fmt.Fprintf(stderr, "%s: 越闸留痕写不进 ⇒ 拒派（%v）\n", progName, aerr)
			return exitBlocked
		}
		fmt.Fprintf(stderr, "%s: ⚠ %s 未核证为属实，按 `--force` 越闸派活（已留痕）\n", progName, c.CID)
	}
	if rc := gapFrontJSONFields(inv, stderr, gapIdeaDispatchFields); rc != exitOK {
		return rc
	}
	desc := strings.TrimSpace(c.Want)
	if desc == "" {
		desc = c.Raw // 老行没有 want ⇒ 拿 raw 当描述（不迁数据）
	}
	if desc == "" {
		inv.setErr("blocked", "cand_bad_payload", "池行的 want/raw 都是空")
		fmt.Fprintf(stderr, "%s: %s 的 want/raw 都是空 ⇒ 无从建 task（拒收 · 池行不动）\n", progName, c.CID)
		return exitBlocked
	}
	// ★ 派出去的任务必须能被判据闸接住（缺口：生成的空壳任务无 steps/无真判据，
	//   派了也没法验收 ⇒ 只能人工补）。判据从建议正文抽反引号命令；抽不到就显式点名待补。
	acc, accReal := gapIdeaAcceptanceFrom(desc)
	if !accReal {
		desc = desc + "【需人工补判据：建议原文未给可执行命令】"
	}
	steps := []map[string]any{
		{"kind": "do", "text": gapIdeaStepText(desc), "do": gapIdeaStepText(desc)},
	}
	accList := []string{}
	if accReal && strings.TrimSpace(acc) != "" {
		steps = append(steps, map[string]any{"kind": "check", "text": acc, "do": "按判据核验", "check": acc})
		accList = append(accList, acc)
	}
	// 抽不到判据 ⇒ acceptance 留空 + 描述已标「需人工补判据」：
	// ✗ 不塞占位命令（空判据步会让步循环「看着有判据、实际没验」）。
	payload := map[string]any{
		"description":   desc,
		"slice_id":      slice,
		"acceptance":    accList,
		"priority":      50,
		"steps":         steps,
		"submitter":     "human",
		"submitter_ref": c.CID,
	}
	// ★ 2026-11-21（Mr2109 定）：抽不到判据 ⇒ **建成就挂着 paused**，不排队、不空转。
	//   实测代价：78 条这种任务被当正常件派出去，跑一步就判「无判据」失败、重试、再失败，
	//   队列空转就是这么来的。补完判据后再 `task resume` 放行（记录不丢）。
	if !accReal {
		payload["initial_status"] = "paused"
	}
	bb, _ := json.Marshal(payload)
	if inv.dryRun {
		inv.changed = boolPtr(false)
		if inv.jsonGiven {
			return selectJSON(stdout, stderr, inv, inv.path, inv.fields, map[string]string{
				"cid": c.CID, "source": c.Source, "status": "dispatched", "task_id": "",
				"slice_id": slice, "pool_total": strconv.Itoa(len(pb.Cands)), "inserted": "false",
			})
		}
		fmt.Fprintf(stdout, "（--dry-run 计划件 · 零副作用）\n")
		fmt.Fprintf(stdout, "  池件     : %s（%d 条）\n", pb.Path, len(pb.Cands))
		fmt.Fprintf(stdout, "  将派活   : %s ⇒ POST /api/tasks（slice_id=%s · submitter_ref=%s）\n", c.CID, slice, c.CID)
		fmt.Fprintf(stdout, "  将回写   : 池行 status=dispatched + task_id（池行**不删**）\n")
		return exitOK
	}
	status, respBody, err := sendJSON(newClient(), http.MethodPost, "/api/tasks", string(bb))
	if err != nil {
		inv.setErr("blocked", "task_submit_failed", err.Error())
		fmt.Fprintf(stderr, "%s: task 提交失败 ⇒ **池行一个字节未动**（%s 仍 status=pending · rc=8）：%v\n", progName, c.CID, err)
		return exitBlocked
	}
	if status >= 400 {
		kind, detail, code := gapTaskSubmitErrCode(status)
		inv.setErr(kind, detail, "task 提交被拒")
		fmt.Fprintf(stderr, "%s: task 提交被拒 http_%d · code=%s ⇒ **池行一个字节未动**（退码 %d）\n",
			progName, status, orDash(errorCodeOf(respBody)), code)
		fmt.Fprintf(stderr, "  原样响应 : %s\n", firstLine(strings.TrimSpace(respBody)))
		return code
	}
	var created struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if uerr := json.Unmarshal([]byte(respBody), &created); uerr != nil || strings.TrimSpace(created.ID) == "" {
		inv.setErr("blocked", "task_response_unparsable", "建任务响应里没有 id")
		fmt.Fprintf(stderr, "%s: task 响应解不出 id（退码 8 · 不猜）：%v · 原样响应: %s\n",
			progName, uerr, firstLine(strings.TrimSpace(respBody)))
		fmt.Fprintf(stderr, "  ⚠ 服务端可能已入队 —— 池行不动；下一步 `zerg task ls --json id,status,submitter_ref` 现查\n")
		return exitBlocked
	}
	taskID := strings.TrimSpace(created.ID)
	// 池写（唯一收口 · 取锁 + 锁内现读 + 按 cid 重放）。
	nArch, werr := gapPoolApply(func(fresh gapPool) (mainL, archL, newL []string, err error) {
		fi := gapPoolIndexOf(fresh, c.CID)
		if fi < 0 {
			return nil, nil, nil, fmt.Errorf("锁内现读：候选 %s 不在池内 ⇒ 本次拒写", c.CID)
		}
		fc := fresh.Cands[fi]
		if fc.Status != "pending" {
			return nil, nil, nil, fmt.Errorf("锁内现读：%s 当前 status=%s ⇒ 只 `pending` 可派活", fc.CID, fc.Status)
		}
		fc.Status, fc.TaskID = "dispatched", taskID
		keep, arch, cerr := gapPoolSweepCompute(fresh, time.Now(), fi, fc)
		if cerr != nil {
			return nil, nil, nil, cerr
		}
		return keep, arch, nil, nil
	})
	if werr != nil {
		inv.setErr("blocked", "pool_unwritable", werr.Error())
		fmt.Fprintf(stderr, "%s: **task 已提交** %s，而池件回写不进（退码 8）：%v\n", progName, taskID, werr)
		fmt.Fprintf(stderr, "  ⇒ 如实报：task 在板上；池里 %s 这一行仍是 pending · 无 task_id\n", c.CID)
		fmt.Fprintf(stderr, "下一步：zerg gap idea ls（看池现态）· zerg task ls --json id,status,submitter_ref\n")
		return exitBlocked
	}
	inv.changed = boolPtr(true)
	poolTotal := len(pb.Cands) - nArch
	if inv.jsonGiven {
		return selectJSON(stdout, stderr, inv, inv.path, inv.fields, map[string]string{
			"cid": c.CID, "source": c.Source, "status": "dispatched", "task_id": taskID,
			"slice_id": slice, "pool_total": strconv.Itoa(poolTotal), "inserted": "true",
		})
	}
	fmt.Fprintf(stdout, "已派活 %s ⇒ task %s · status=dispatched（池行**不删** · 池仍 %d 条）\n", c.CID, taskID, poolTotal)
	fmt.Fprintf(stdout, "  片       : %s\n", slice)
	fmt.Fprintf(stdout, "  下一步   : zerg gap idea sync %s --yes（task 结案后回写池行）\n", c.CID)
	return exitOK
}

// gapTaskSubmitErrCode —— task 提交的 http 错 ⇒ (kind, detail, rc)。
func gapTaskSubmitErrCode(status int) (string, string, int) {
	switch {
	case status == http.StatusBadRequest || status == http.StatusUnprocessableEntity:
		return "usage", "task_submit_rejected", exitUsage
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return "blocked", "task_submit_unauthorized", exitBlocked
	default:
		return "blocked", "task_submit_failed", exitBlocked
	}
}

// cmdGapIdeaSync —— `zerg gap idea sync [<cid>|--all]`：读 task 状态回写池行。
//
// 判据（设计稿 §8）：
//
//	task done       ⇒ 池行 status=done + close_evidence={cmd,rc,sha16}（rc=0）
//	task 非 done    ⇒ 池行不动（rc=0 · 如实报当前 status）
//	读不到 task     ⇒ rc=8 且池行**不改**（点名是哪一格读不到）
func cmdGapIdeaSync(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		inv.setErr("usage", "json_fields_required", "--json 不给字段")
		fmt.Fprintf(stderr, "%s: `--json` 要给逗号分隔的字段（本族口径 = 用法错 2）\n", progName)
		fmt.Fprintf(stderr, "可选字段: %s\n", strings.Join(gapIdeaSyncFields, ","))
		return exitUsage
	}
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	if inv.all && len(inv.args) > 0 {
		inv.setErr("usage", "too_many_targets", "--all 与位置参数互斥")
		fmt.Fprintf(stderr, "%s: `gap idea sync` 只收一种目标：`<cid>` 或 `--all`（两者同给 ⇒ 用法错 2）\n", progName)
		return exitUsage
	}
	if !inv.all {
		if _, rc := gapIdeaArityOne(inv, stderr, "sync"); rc != exitOK {
			return rc
		}
	}
	if !inv.dryRun && !inv.yes {
		inv.setErr("usage", "yes_required", "缺 --yes")
		fmt.Fprintf(stderr, "%s: 缺 `--yes`（D2 档 · 本族写面口径）—— 池件一个字节不写\n", progName)
		fmt.Fprintf(stderr, "  将做     : 现读 /api/tasks ⇒ 只把 `done` 的那些池行回写成 status=done + close_evidence\n")
		fmt.Fprintf(stderr, "  未执行   : 缺 `--yes` ⇒ 不执行（fail-closed：从不提问）\n")
		return exitUsage
	}
	pb, rc, ok := gapReadPoolOrDie(inv, stderr)
	if !ok {
		return rc
	}
	// 选目标行（只认 dispatched · 有 task_id 的那些）。
	targets := []int{}
	if inv.all {
		for i, c := range pb.Cands {
			if c.Status == "dispatched" && c.TaskID != "" {
				targets = append(targets, i)
			}
		}
		if len(targets) == 0 {
			inv.changed = boolPtr(false)
			inv.setErr("failed", "no_match", "零命中")
			fmt.Fprintf(stderr, "零命中：池里没有 `status=dispatched` 且有 task_id 的行（退码 1）\n")
			return exitFail
		}
	} else {
		idx, brc := gapIdeaCandBy(inv, pb, stderr, "sync")
		if brc != exitOK {
			return brc
		}
		c := pb.Cands[idx]
		if c.Status != "dispatched" || c.TaskID == "" {
			inv.changed = boolPtr(false)
			inv.setErr("failed", "no_match", "该行不是 dispatched")
			fmt.Fprintf(stderr, "%s: %s 当前 status=%s · task_id=%q ⇒ 没有可同步的 task（退码 1 · 池行不动）\n",
				progName, c.CID, c.Status, c.TaskID)
			fmt.Fprintf(stderr, "  先派活 : zerg gap idea dispatch %s --slice-id <片> --yes\n", c.CID)
			return exitFail
		}
		targets = append(targets, idx)
	}
	if rc := gapFrontJSONFields(inv, stderr, gapIdeaSyncFields); rc != exitOK {
		return rc
	}
	// 现读任务面（逐条按 task_id 精确读）：任一条读不到 ⇒ 8（池行一个字节不改）。
	tasks := make([]gapTaskRow, 0, len(targets))
	digestParts := []string{}
	for _, i := range targets {
		c := pb.Cands[i]
		t, dg, terr := gapReadTask(c.TaskID)
		if terr != nil {
			inv.setErr("blocked", "task_read_failed", terr.Error())
			fmt.Fprintf(stderr, "%s: 读不到任务面 ⇒ **池行一个字节未改**（退码 8）：%v\n", progName, terr)
			fmt.Fprintf(stderr, "  下一步 : zerg task show %s --json id,status（先确认主控可读）\n", c.TaskID)
			return exitBlocked
		}
		tasks = append(tasks, t)
		digestParts = append(digestParts, dg)
	}
	digest := sha256Of([]byte(strings.Join(digestParts, "\x00")))
	// 逐目标判定（不在锁内碰盘）。
	type syncPlan struct {
		idx    int
		cid    string
		status string
		task   gapTaskRow
		done   bool
		found  bool
	}
	plans := []syncPlan{}
	unmatched := []string{}
	for _, i := range targets {
		c := pb.Cands[i]
		t, found := gapTaskMatch(tasks, c)
		pl := syncPlan{idx: i, cid: c.CID, status: c.Status, task: t, found: found}
		if found {
			pl.done = t.Status == "done"
			pl.status = t.Status
		} else {
			unmatched = append(unmatched, c.CID)
		}
		plans = append(plans, pl)
	}
	single := !inv.all
	if single && len(unmatched) > 0 {
		c := pb.Cands[targets[0]]
		inv.setErr("blocked", "task_not_found", "读不到该建议对应的 task")
		fmt.Fprintf(stderr, "%s: 读不到 %s 对应的 task（task_id=%q · submitter_ref 也对不上）⇒ **池行未改**（退码 8）\n",
			progName, c.CID, c.TaskID)
		fmt.Fprintf(stderr, "  ⇒ 「读不到」不许当「没完成」：不写池、不猜状态\n")
		return exitBlocked
	}
	if inv.dryRun {
		inv.changed = boolPtr(false)
		rows := []map[string]string{}
		for _, pl := range plans {
			rows = append(rows, map[string]string{
				"cid": pl.cid, "status": pl.status, "task_id": pl.task.ID,
				"task_status": pl.status, "would": gapBoolText(pl.found && pl.done), "pool_total": strconv.Itoa(len(pb.Cands)),
			})
		}
		return listCmd(inv, stdout, stderr, gapIdeaSyncFields, rows)
	}
	// 只回写 done 的那些；其余一个字节不改。
	writeIdx := []int{}
	for _, pl := range plans {
		if pl.found && pl.done {
			writeIdx = append(writeIdx, pl.idx)
		}
	}
	nArch := 0
	if len(writeIdx) > 0 {
		var werr error
		nArch, werr = gapPoolApply(func(fresh gapPool) (mainL, archL, newL []string, err error) {
			lines := make([]string, len(fresh.Lines))
			copy(lines, fresh.Lines)
			for _, i := range writeIdx {
				c := pb.Cands[i]
				fi := gapPoolIndexOf(fresh, c.CID)
				if fi < 0 {
					return nil, nil, nil, fmt.Errorf("锁内现读：候选 %s 不在池内 ⇒ 本次拒写", c.CID)
				}
				fc := fresh.Cands[fi]
				if fc.Status != "dispatched" {
					return nil, nil, nil, fmt.Errorf("锁内现读：%s 当前 status=%s ⇒ 只 `dispatched` 可同步", fc.CID, fc.Status)
				}
				t, found := gapTaskMatch(tasks, fc)
				if !found || t.Status != "done" {
					continue // 期间被改过 ⇒ 本行不写（fail-closed · 只写 done）
				}
				fc.Status = "done"
				fc.CloseEvidence = &gapCloseEvidence{Cmd: gapSyncReadCmd + " " + fc.TaskID + " --json id,status", RC: 0, SHA16: shortSHA(digest)}
				b, merr := json.Marshal(fc)
				if merr != nil {
					return nil, nil, nil, merr
				}
				lines[fi] = string(b)
			}
			return lines, nil, nil, nil
		})
		if werr != nil {
			inv.setErr("blocked", "pool_unwritable", werr.Error())
			fmt.Fprintf(stderr, "%s: 池件写不进 ⇒ 一个字节没改（退码 8）：%v\n", progName, werr)
			return exitBlocked
		}
	}
	inv.changed = boolPtr(len(writeIdx) > 0)
	rows := []map[string]string{}
	for _, pl := range plans {
		poolStatus := "dispatched"
		if pl.found && pl.done {
			poolStatus = "done"
		}
		rows = append(rows, map[string]string{
			"cid": pl.cid, "status": poolStatus, "task_id": pl.task.ID,
			"task_status": pl.status, "updated": gapBoolText(pl.found && pl.done),
			"pool_total": strconv.Itoa(len(pb.Cands) - nArch),
		})
	}
	return listCmd(inv, stdout, stderr, gapIdeaSyncFields, rows)
}

func gapBoolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// gapIdeaAcceptanceFrom —— 从建议正文抽一条可执行验收命令。
//
// 优先取反引号包着的命令（zerg / go / cd / cargo 开头）；抽不到返回 real=false，
// 由调用方在描述里标「需人工补判据」——不许给空壳任务还当完成。
func gapIdeaAcceptanceFrom(desc string) (acc string, real bool) {
	for i := 0; i < len(desc); i++ {
		if desc[i] != 96 { // 反引号
			continue
		}
		j := strings.IndexByte(desc[i+1:], 96)
		if j < 0 {
			break
		}
		cand := strings.TrimSpace(desc[i+1 : i+1+j])
		for _, pre := range []string{"zerg ", "go ", "cd ", "cargo "} {
			if strings.HasPrefix(cand, pre) {
				return cand, true
			}
		}
		i += j
	}
	return "", false
}

// gapIdeaStepText —— 生成的 do 步文本：建议正文压成一行、截断，便于任务面直读。
func gapIdeaStepText(desc string) string {
	d := strings.Join(strings.Fields(desc), " ")
	if r := []rune(d); len(r) > 120 {
		d = string(r[:120]) + "..."
	}
	return "按建议实施：" + d
}
