// family_model_core.go —— `model` 与 `core` 两族（§三 E / C 族 · §7.1 `P11` · §十二 `P-029`）。
//
// 口径三条（照 §三 与 §十二，不自造）：
//
//	① **`model` 与 `machine` 不是一回事**（§十二 `P-029` 点名的重名坑）：`model` 族的对象是
//	   **模型 id**（`/api/fleet/models` 里的 id），`agent` 族的对象是**机器名**。两族的
//	   `--json` 字段名也分家（这里不出现 `machine` 之外的混用）。
//	② `core` 族 = **主控自身**（§三 C 族）：`status` 只读 · `daemon ls` 读**本机件**（scripts/svc/）·
//	   `start`/`restart`/`stop`/`reload`/`update` 是危险档（`stop` 要 `--confirm=<主机名>`）。
//	③ `model opts` 的两条端点**逐字取真源**（`core/cmd/zerg-core/main.go:176-177`）：
//	   `GET /api/models/{name}/adapter-opts` · `PUT /api/models/{name}/adapter-opts`。
//	   响应键 `model`/`schema`/`note` 就是 `--json` 的字段名（不另造词汇）。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ---- model 族：单模型 / 适配器选项 --------------------------------------------------------

// cmdModelShow —— `zerg model show <模型 id>`（只读）：从 `/api/fleet/models` 里挑**全部命中该 id 的候选**
// （多机同名逐条成行 —— 不再只留最后一条；单候选仍恰好 1 条）。
func cmdModelShow(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) == 0 {
		fmt.Fprintf(stderr, "%s: `model show` 要一个模型 id（先 `zerg model ls`）\n", progName)
		inv.setErr("usage", "missing_target", "缺模型 id")
		return exitUsage
	}
	want := inv.args[0]
	fields := []string{"id", "host", "backend", "modality", "mem_gb", "peak_mem_gb", "file", "registry_id", "running", "runtime_state"}
	// ★ 缺口 `GAP-20260926-231` ②（2026-10-04 · 本枚）：**字段面前置判定** —— 把 `--json`
	//   的字段名校验从「fetch 之后 → `listCmd`→`selectJSONList`→`marshalObject` 逐行查 row
	//   缺键」前移到**取数之前**（与 `family_code.go` 的 `GAP-20260928-141` 同款 · 与本族
	//   「用法面先判、零副作用」一致）。改前给一枚坏字段会**先打一圈主控**：主控打不到时退
	//   `12 UNREACHABLE`（把「字段名写错」这个**用法错盖掉**），主控在时白跑一次往返。
	//   命中非法 ⇒ 与 fetch 之后那条**同 kind 同 detail 同退码**（`json_field_unknown` ·
	//   `reportBadField` 逐字同文案）；一个字段都不给 ⇒ 走既有 `requireFields`（同 kind/detail）。
	//   合法形态 ⇒ 不进这一块（行为一个字节不变）。
	if inv.jsonGiven {
		if len(inv.fields) == 0 {
			return requireFields(inv, stderr)
		}
		allowed := map[string]bool{}
		for _, f := range fields {
			allowed[f] = true
		}
		for _, f := range inv.fields {
			if !allowed[f] {
				inv.setErr("usage", "json_field_unknown:"+f, fmt.Sprintf("未知字段 %q", f))
				return reportBadField(stderr, inv.path, f)
			}
		}
	}
	c := newClient()
	var resp jsonObj
	if rc := fetchInv(inv, c, "/api/fleet/models", &resp, stderr); rc != exitOK {
		return rc
	}
	// 运行态两格（`running` / `runtime_state`）的**真源**：子端 `GET /eggs`
	// （卵清单 `eggs[]` 的 `port`/`state` ＋ 驻留账本 `residency[]` 的 `state`）。
	// 名册只读一次（同机多候选共用一份子端回据 —— 不让 N 枚候选打 N 圈）。
	addrs, names, rosterRC := agentFleetAddrs(io.Discard)
	rosterWhy := ""
	if rosterRC != exitOK {
		rosterWhy = fmt.Sprintf("名册件 %s 读不到 ⇒ 拿不到子端地址", agentFleetAddrFileRel)
	}
	runtimeCache := map[string]modelHostRuntime{}
	notes := []string{}
	rows := []map[string]string{}
	ids := []string{}
	for _, it := range asList(resp["models"]) {
		o := asObj(it)
		if o == nil {
			continue
		}
		ids = append(ids, cell(o["id"]))
		if cell(o["id"]) == want {
			// ★ 缺口 `GAP-20260926-87`（本枚）：端点载荷里**没有** `peak_mem_gb` 这一键 ⇒ 行面**新接档案读取**补它。
			//   值 = **实测峰值**（事实），真源 `~/.zerg/egg-profiles/<模型 id>.yaml` 的 `peak_mem_gb` 一键
			//   （读法与 `gateway.ProfileCtxWindow` 同源：只扫一行 · 忽略注释 · 文件名大小写不敏感兜底）。
			//   档案里读不到 ⇒ **整键略去**（照 `GAP-20260926-11` 口径：在册但本行缺值 ⇒ 略键，
			//   ✗ 不落 `0`/空串 —— 缺席与真值 0 必须可分）。
			row := project(o, fields)
			if v, ok := peakMemGBFromProfile(cell(o["id"])); ok {
				row["peak_mem_gb"] = v
			} else {
				delete(row, "peak_mem_gb")
			}
			// ★ 缺口 `task-1793900678904658000`（【指路缺失】）：此前 `model show` 只有跨主机**注册表**，
			//   没有运行态、也没有指向「跑没跑」的指路 ⇒ 读者拿这一条判不了「在跑 / 没跑」。
			//   现在两格：`running`（true/false/unknown）＋ `runtime_state`（**逐字取真源**的词：
			//   子端 `/eggs` 的 `state`（ready/idle_armed/loading/crashed/…）或驻留账本的 `state`
			//   （loaded/vanished/released））；读不到 ⇒ 两格 `unknown` ＋ **点名原因**（不打空串、不编枚举）。
			running, rtState, why := modelRuntimeOf(cell(o["host"]), cell(o["id"]), cell(o["registry_id"]), addrs, names, rosterWhy, runtimeCache)
			row["running"], row["runtime_state"] = running, rtState
			if why != "" {
				notes = append(notes, fmt.Sprintf("%s@%s 运行态读不到：%s（running=%s · runtime_state=%s）",
					cell(o["id"]), cell(o["host"]), why, running, rtState))
			}
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		sort.Strings(ids)
		fmt.Fprintf(stderr, "%s: 模型面里没有 %q\n", progName, want)
		if s := nearestName(want, ids); s != "" {
			fmt.Fprintf(stderr, "最像的合法输入: %s\n", s)
		}
		inv.setErr("unsupported_on_node", "unknown_model", "模型面里没有这个 id")
		return exitUsage
	}
	for _, n := range notes {
		fmt.Fprintf(stderr, "%s: %s\n", progName, n)
	}
	if len(notes) > 0 {
		fmt.Fprintf(stderr, "运行态详情：%s agent engines <机>（同一份子端 `/eggs` 回据；机读：`--json running,runtime_state`）\n", progName)
	}
	return listCmd(inv, stdout, stderr, fields, rows)
}

// ---- 运行态：真源 = 子端 `GET /eggs`（`eggs[]` ＋ 驻留账本 `residency[]`）---------------------
//
// 口径三条（不自造枚举 · 与 `agent engines` / `egg ls` 同一份回据、同一套判据词）：
//
//	① `running` 只有三个值：`true` / `false` / `unknown`。
//	   `true`  = 子端 `/eggs` 里这一枚 `port > 0`（与 `agent engines`、主控 `control.go` 的
//	             `Ready = Port > 0 && state ∈ {ready, idle_armed}` 同一判据「端口在听」）；
//	   `false` = **两处正面证据**之一：卵条目在而 `port = 0`，或驻留账本 `state ∈ {vanished, released}`；
//	   `unknown` = 读不到（名册件缺 / 机不在册 / 子端不通 / 子端根本没有这一枚）。
//	② `runtime_state` **逐字**取真源那一个词，不改写、不翻译、不造同义词：
//	   子端 `/eggs` 的 `state`（`ready` / `idle_armed` / `loading` / `crashed` / `draining` / …）
//	   或驻留账本的 `state`（`loaded` / `vanished` / `released`）；读不到 ⇒ `unknown`。
//	③ 取不到 ⇒ **逐条点名原因**（机不在册 / 子端不通 / 模型未注册 / 名册件读不到），
//	   ✗ 静默空串 —— 「读不到」与「没在跑」是**两个结论**（§九 M3）。
const modelRuntimeUnknown = "unknown"

// modelHostRuntime —— 一台机的**一次** `/eggs` 回据（只读投影，不做判定）。
type modelHostRuntime struct {
	ok        bool                // 打到且载荷是合法 JSON
	why       string              // ok=false 时点名原因
	eggs      []map[string]string // eggs[] 每枚：model / egg_id / state / port
	residency []map[string]string // residency[] 每条：model / egg_id / state / reason
}

// modelHostEggs 打子端 `/eggs`（15s · 与 `agent engines` 同一超时）；取不到 ⇒ ok=false ＋ 原因文本。
func modelHostEggs(a agentAddr) modelHostRuntime {
	status, body, err := agentChildDo(a, http.MethodGet, "/eggs", "", 15*time.Second)
	if err != nil {
		return modelHostRuntime{why: "子端不通（GET /eggs：" + err.Error() + "）"}
	}
	if status != http.StatusOK {
		return modelHostRuntime{why: fmt.Sprintf("子端不通（GET /eggs ⇒ HTTP %d）", status)}
	}
	var doc jsonObj
	if uerr := json.Unmarshal([]byte(body), &doc); uerr != nil {
		return modelHostRuntime{why: "子端不通（/eggs 响应不是合法 JSON：" + uerr.Error() + "）"}
	}
	rt := modelHostRuntime{ok: true}
	for _, it := range asList(doc["eggs"]) {
		o := asObj(it)
		if o == nil {
			continue
		}
		rt.eggs = append(rt.eggs, map[string]string{
			"model": cell(o["model"]), "egg_id": cell(o["egg_id"]),
			"state": cell(o["state"]), "port": cell(o["port"]),
		})
	}
	for _, it := range asList(doc["residency"]) {
		o := asObj(it)
		if o == nil {
			continue
		}
		rt.residency = append(rt.residency, map[string]string{
			"model": cell(o["model"]), "egg_id": cell(o["egg_id"]),
			"state": cell(o["state"]), "reason": cell(o["reason"]),
		})
	}
	return rt
}

// modelRuntimeEntryOf 在 `eggs[]` / `residency[]` 里认这一枚模型。
// 认两个名字：名册 id（`id`）与注册表 id（`registry_id`，见 `core/internal/contract/model-id-map.json`
// 的显式映射）—— 两者都是**载荷里现成的键**，✗ 不做模糊/前缀/大小写折叠兜底。
func modelRuntimeEntryOf(list []map[string]string, model, alias string) (map[string]string, bool) {
	for _, e := range list {
		for _, want := range []string{model, alias} {
			if want == "" {
				continue
			}
			if e["model"] == want || e["egg_id"] == want {
				return e, true
			}
		}
	}
	return nil, false
}

// modelRuntimeOf 一格运行态 ⇒ (running, runtime_state, 点名原因)。
// 原因为空 = 读到了（`running` 是 true/false 的真结论）；非空 = 读不到，调用方逐条打给人。
func modelRuntimeOf(host, model, alias string, addrs map[string]agentAddr, names []string,
	rosterWhy string, cache map[string]modelHostRuntime) (string, string, string) {
	if rosterWhy != "" {
		return modelRuntimeUnknown, modelRuntimeUnknown, rosterWhy
	}
	a, ok := addrs[host]
	if !ok {
		return modelRuntimeUnknown, modelRuntimeUnknown, fmt.Sprintf(
			"机不在册（%s 的 `fleet:` 段没有 %q；在册机器：%s）",
			agentFleetAddrFileRel, host, strings.Join(names, " · "))
	}
	rt, hit := cache[host]
	if !hit {
		rt = modelHostEggs(a)
		cache[host] = rt
	}
	if !rt.ok {
		return modelRuntimeUnknown, modelRuntimeUnknown, rt.why
	}
	if e, found := modelRuntimeEntryOf(rt.eggs, model, alias); found {
		port, _ := strconv.Atoi(e["port"])
		if port > 0 {
			if e["state"] == "" {
				// 端口在听（running=true 有据），状态词没给 ⇒ 状态这一格如实读不到。
				return "true", modelRuntimeUnknown, "子端 /eggs 该卵没有 state 键 ⇒ 状态词读不到"
			}
			return "true", e["state"], ""
		}
		// 卵条目在、端口不在听 ⇒ **不在跑**（正面证据，不是「读不到」）。
		if e["state"] != "" {
			return "false", e["state"], ""
		}
		if r, found := modelRuntimeEntryOf(rt.residency, model, alias); found && r["state"] != "" {
			return "false", r["state"], ""
		}
		return "false", modelRuntimeUnknown, "子端 /eggs 该卵没有 state、驻留账本也无记录 ⇒ 状态词读不到"
	}
	// `/eggs` 没有这一枚 ⇒ 看驻留账本（缺口 `GAP-20261018-13` 的证据面）。
	if r, found := modelRuntimeEntryOf(rt.residency, model, alias); found && r["state"] != "" {
		if r["state"] == "vanished" || r["state"] == "released" {
			// 两处一致：账本说它不在了、`/eggs` 也没有它 ⇒ 不在跑（`vanished` = 掉线、`released` = 人按的停）。
			return "false", r["state"], ""
		}
		// 账本说 `loaded` 而 `/eggs` 无这一枚 ⇒ 两处**对不上** ⇒ 不给结论（✗ 挑一边当真）。
		return modelRuntimeUnknown, r["state"],
			fmt.Sprintf("两处对不上（驻留账本 state=%s，而 /eggs 无该卵条目）⇒ 不给结论", r["state"])
	}
	return modelRuntimeUnknown, modelRuntimeUnknown,
		"模型未注册（子端 /eggs 无此模型的卵、驻留账本也无记录）"
}

// peakMemGBFromProfile —— 从实测档案 `<模型 id>.yaml` 读 `peak_mem_gb`（**实测峰值** · 原样文本）。
//
// ★ 缺口 `GAP-20260926-87`（本枚）：`mem_gb`（名册声明的容量**意图**）与**实测峰值**此前只能靠人读
// 注释判断头寸是否合理 ⇒ 本格把**事实**（实测峰值）摆到同一条 `model show` 行上，与 `mem_gb` 同屏可比。
//
// 真源与读法与 `gateway.ProfileCtxWindow`（`core/internal/gateway/eggprofile.go:34`）逐字同源：
// 只扫一行 · 忽略 `#` 注释 · 文件名精确不中时**大小写不敏感**兜底（复用本包 `readEggProfileFile` /
// `eggProfileDir`，与子端 `monitor` 一族同口径）。无档案 / 无该键 / 空值 ⇒ ("", false)
// （如实 —— **绝不编造**峰值）。
func peakMemGBFromProfile(id string) (string, bool) {
	dir := eggProfileDir()
	if dir == "" || strings.TrimSpace(id) == "" {
		return "", false
	}
	b, ok := readEggProfileFile(dir, id)
	if !ok {
		return "", false
	}
	for _, line := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "#") || !strings.HasPrefix(t, "peak_mem_gb:") {
			continue
		}
		v := strings.TrimSpace(strings.TrimPrefix(t, "peak_mem_gb:"))
		if v == "" {
			continue
		}
		return v, true
	}
	return "", false
}

// cmdModelOpts —— `zerg model opts get|set <模型 id>`。
//
//	get：只读，投影 `GET /api/models/{name}/adapter-opts`（键 `model`/`schema`/`note` 逐字）。
//	set：D2 写面（**实时生效** ⇒ 要 `--yes`）；参数用可重复的 `--set k=v` 给，
//	     PUT 体就是这些键值 —— **不替主控编键名**（认不认由主控判，错误码逐字透传）。
func cmdModelOpts(inv *invocation, stdout, stderr io.Writer) int {
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	if len(inv.args) < 2 {
		fmt.Fprintf(stderr, "%s: 用法：`zerg model opts get <模型 id>` / `zerg model opts set <模型 id> --set k=v [--yes]`\n", progName)
		inv.setErr("usage", "missing_target", "缺动作（get/set）或模型 id")
		return exitUsage
	}
	action, name := inv.args[0], inv.args[1]
	switch action {
	case "get":
		// 只读：一次 GET。失败面**把主控的码逐字打出来**（透传不翻译）——
		// 例：这台上没适配器的模型主控回 `404 {"error":{"type":"MODEL_NO_ADAPTER"}}`。
		status, respBody, err := sendJSON(newClient(), "GET", "/api/models/"+name+"/adapter-opts", "")
		if err != nil {
			code := errorCodeOf(respBody)
			kind := "upstream_error"
			if status == 404 {
				kind = "unsupported_on_node"
			}
			inv.setErr(kind, code, "主控拒绝了这次读取")
			fmt.Fprintf(stderr, "%s: 主控 /api/models/%s/adapter-opts ⇒ http_%d · code=%s\n",
				progName, name, status, orDash(code))
			fmt.Fprintf(stderr, "主控原样响应: %s\n", strings.TrimSpace(respBody))
			fmt.Fprintf(stderr, "（码**逐字透传、命令面不翻译**）\n")
			fmt.Fprintf(stderr, "error.kind=%s · retryable=%t · remedy=%s\n", kind, retryableOf(kind), remedyOf(kind))
			return codeOfKind(kind)
		}
		var resp jsonObj
		if err := json.Unmarshal([]byte(respBody), &resp); err != nil {
			inv.setErr("failed", "bad_payload", "响应不是 JSON")
			fmt.Fprintf(stderr, "%s: 适配器面响应不是 JSON：%v\n", progName, err)
			return exitFail
		}
		row := project(resp, []string{"model", "schema", "note"})
		if row["model"] == "" {
			row["model"] = name
		}
		return listCmd(inv, stdout, stderr, []string{"model", "schema", "note"}, []map[string]string{row})
	case "set":
		body := map[string]any{}
		for _, kv := range inv.setPairs {
			k, v, ok := strings.Cut(kv, "=")
			if !ok || strings.TrimSpace(k) == "" {
				inv.setErr("usage", "bad_set_pair", "--set 要 `键=值` 形态")
				fmt.Fprintf(stderr, "%s: `--set` 要 `键=值`（给的是 %q）\n", progName, kv)
				return exitUsage
			}
			body[strings.TrimSpace(k)] = coerceScalar(strings.TrimSpace(v))
		}
		payloadBytes, _ := json.Marshal(body)
		payload := string(payloadBytes)
		if len(body) == 0 {
			inv.setErr("usage", "no_params", "一个 `--set` 都没给（主控会回 NO_PARAMS）")
			fmt.Fprintf(stderr, "%s: 至少给一个 `--set 键=值`（主控对空体回 `NO_PARAMS`）\n", progName)
			return exitUsage
		}
		if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
			return rc
		}
		if inv.dryRun {
			fmt.Fprintln(stdout, "计划件（--dry-run · 零副作用 —— 未执行、未改任何状态）")
			fmt.Fprintf(stdout, "  动作     : %s model opts set\n", progName)
			fmt.Fprintf(stdout, "  请求     : PUT %s/api/models/%s/adapter-opts\n", newClient().base, name)
			fmt.Fprintf(stdout, "  请求体   : %s\n", payload)
			fmt.Fprintf(stdout, "  它会动   : 该模型的适配器参数（**编辑后实时生效、不重启**；持久化重启恢复）\n")
			// `Q-021`（波① `T3`）**两档同一张授权表**：干跑不只出计划，还要把**真跑要什么**写明
			// （缺这一行 = 两档判据分叉：人按干跑准备，真跑却要 `--yes`）。
			fmt.Fprintf(stdout, "  授权判据 : 真跑要 `--yes`（D2 档）—— 干跑与真跑**同一张表**：缺它 ⇒ 退码 2（不执行）\n")
			fmt.Fprintf(stdout, "  错误码   : NO_PARAMS · INVALID_PARAMS · ADAPTER_OPTIONS_FAILED · MODEL_NO_ADAPTER（**逐字透传**）\n")
			fmt.Fprintf(stdout, "  来源     : §三 E 族 · §7.1 P11 · 开工单 T-45\n")
			fmt.Fprintln(stderr, "（--dry-run：只出计划件 · 零副作用 —— 未执行、未改任何状态）")
			return exitOK
		}
		if !inv.yes {
			inv.setErr("usage", "yes_required", "D2 档缺 --yes ⇒ 不执行")
			guardMarkDecision(inv, guardDecisionApproval)
			fmt.Fprintf(stderr, "%s: `model opts set` 是 D2 档（**实时生效**）—— 缺 --yes ⇒ 不执行\n", progName)
			fmt.Fprintf(stderr, "先看计划件：%s model opts set %s --set k=v --dry-run\n", progName, name)
			return exitUsage
		}
		status, respBody, err := putJSON(newClient(), "/api/models/"+name+"/adapter-opts", payload)
		if err != nil {
			inv.setErr("unreachable", "dial_failed", err.Error())
			fmt.Fprintf(stderr, "%s: 打不到主控：%v\n", progName, err)
			return exitUnreachable
		}
		if status >= 400 {
			code := errorCodeOf(respBody)
			inv.setErr("usage", code, "主控拒绝了这次参数更新")
			fmt.Fprintf(stderr, "%s: 主控拒绝（http_%d）· code=%s\n", progName, status, orDash(code))
			fmt.Fprintf(stderr, "主控原样响应: %s\n", strings.TrimSpace(respBody))
			return exitUsage
		}
		row := map[string]string{"model": name, "updated": payload, "result": strings.TrimSpace(respBody)}
		return listCmd(inv, stdout, stderr, []string{"model", "updated", "result"}, []map[string]string{row})
	default:
		inv.setErr("usage", "bad_action", "`model opts` 的动作只有 get / set")
		fmt.Fprintf(stderr, "%s: `model opts` 的动作只有 `get` / `set`（给的是 %q）\n", progName, action)
		return exitUsage
	}
}

// putJSON —— 另一处写面出口（与 postJSON 同一形状；失败面把 http 状态与原样响应体带回来）。
func putJSON(c *client, path, body string) (int, string, error) {
	return sendJSON(c, "PUT", path, body)
}

// coerceScalar 把 `--set k=v` 的值转成 JSON 标量（数字/布尔认出来，其余当字符串）：
// 这样 `--set temperature=0.8` 送的是 0.8 而不是 "0.8"（主控的适配器参数是数值）。
func coerceScalar(v string) any {
	switch v {
	case "true":
		return true
	case "false":
		return false
	}
	var f float64
	if err := json.Unmarshal([]byte(v), &f); err == nil {
		return f
	}
	return v
}

// ---- core 族：主控自身 ---------------------------------------------------------------------

// cmdCoreStatus —— `zerg core status`（只读 · 投影 `/api/core/status`）。
func cmdCoreStatus(inv *invocation, stdout, stderr io.Writer) int {
	c := newClient()
	var resp jsonObj
	if rc := fetchInv(inv, c, "/api/core/status", &resp, stderr); rc != exitOK {
		return rc
	}
	keys := []string{}
	for k := range resp {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	row := map[string]string{}
	for _, k := range keys {
		row[k] = cell(resp[k])
	}
	display := keys
	if len(display) > 8 {
		display = display[:8]
	}
	return listCmd(inv, stdout, stderr, display, []map[string]string{row})
}

// cmdCoreLogs —— `zerg core logs`：读 `/api/core/logs`（主控最近日志，只读面）。
// 路由已接（cmd/zerg-core/main.go:237 · GET /api/core/logs）；handler 读到什么报什么，
// 不吞错、不冒充「没有日志」（§九 M20 O2）。
func cmdCoreLogs(inv *invocation, stdout, stderr io.Writer) int {
	c := newClient()
	_, respBody, err := sendJSON(c, "GET", "/api/core/logs", "")
	var he *httpError
	if asHTTP(err, &he) {
		switch he.status {
		case http.StatusUnauthorized, http.StatusForbidden:
			inv.setErr("unauthenticated", "auth_required", fmt.Sprintf("主控 %s 拒绝访问（http_%d）", he.path, he.status))
			fmt.Fprintf(stderr, "%s: 未认证（主控 %s 返回 http_%d）· 请备好令牌\n", progName, he.path, he.status)
			return exitAuth
		case http.StatusNotFound:
			inv.setErr("failed", "logs_route_absent", fmt.Sprintf("主控面 %s 未注册（handler 在、路由没接）", he.path))
			fmt.Fprintf(stderr, "%s: `%s` ⇒ **%d**（handler 在 core/internal/api/control.go:824，路由没接）\n", progName, he.path, he.status)
			fmt.Fprintf(stderr, "⇒ 主控日志**拿不到**，不给结论（退码 2 · kind=failed）\n")
			fmt.Fprintf(stderr, "不做的：不读 /tmp 文件顶替（§九 M20 O2）\n")
			return exitFail
		default:
			inv.setErr("failed", "logs_unreadable", fmt.Sprintf("主控 %s 返回 http_%d：", he.path, he.status)+strings.TrimSpace(respBody))
			fmt.Fprintf(stderr, "%s: 取主控日志失败（%s ⇒ http_%d）\n%s\n", progName, he.path, he.status, strings.TrimSpace(respBody))
			return exitFail
		}
	}
	if err != nil {
		inv.setErr("unreachable", "dial_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 打不到主控：%v\n", progName, err)
		return exitUnreachable
	}
	fmt.Fprintf(stderr, "%s: 主控日志（%s）\n%s\n", progName, firstLine(respBody), respBody)
	return exitOK
}

// coreDaemonDirs —— `core daemon ls` 的扫描面：**本机的服务脚本**（scripts/svc/）。
// 判据（开工单 T-45 ③）：`scripts/svc/` 5 件**逐件可查**。
func coreDaemonScripts(root string) []string {
	dir := filepath.Join(root, "scripts", "svc")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := []string{}
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out
}

// coreDaemonLaunchdState —— ★B100 只增：`launchctl list` 的**只读快照**（label → [pid, 退出码]）。
// 硬规矩：只跑只读的 `launchctl list`，**不启停 / 不加载 / 不卸载**；读不到 ⇒ 空表（调用方列「-」）。
func coreDaemonLaunchdState() (map[string][2]string, string) {
	out := map[string][2]string{}
	b, err := exec.Command("launchctl", "list").Output()
	if err != nil {
		return out, fmt.Sprintf("`launchctl list` 跑不起来：%v", err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 3 {
			continue
		}
		out[strings.TrimSpace(f[2])] = [2]string{strings.TrimSpace(f[0]), strings.TrimSpace(f[1])}
	}
	return out, ""
}

// coreDaemonLsFields —— `core daemon ls` 的显示/接收字段（**唯一真源**：显示面与下面 `--json`
// 前置判定同用一份；`pid`/`exit`/`loaded` 是 `--declared` 的只增三格）。
var coreDaemonLsFields = []string{"name", "script", "declared", "note", "pid", "exit", "loaded"}

// cmdCoreDaemonLs —— `zerg core daemon ls [--declared]`（只读 · 本机面）：`scripts/svc/` 逐件 + 声明面。
//
// 为什么并进 `core` 而不新立 `svc` 族（§7.1 `P11` 的推荐口径）：服务族与构建族共用
// 「制品/入口」这一套概念，再立一族就是把同一件事说两遍。
//
// ★ `T2`（波① `Q-057`）两处改造：
//
//	① `declared` 列**不再全「否」**：匹配口径修好 —— 拿脚本的**仓根相对路径**去比声明件的
//	   **`程序` 列**（`/bin/bash scripts/svc/zerg-core-daemon.sh` 里带它），而不是拿脚本名去比
//	   **服务名**列（今天五条全「否」的病根）。
//	② `--declared` 并给**幽灵段**：条数与 `zerg doctor` 的「回收候选（幽灵服务）」**同源同值**
//	   （同一个 `ghostProcesses()`）—— 「看得出幽灵」不必先跑 `doctor`。
func cmdCoreDaemonLs(inv *invocation, stdout, stderr io.Writer) int {
	// ★ 缺口 `GAP-20260926-231` ②（2026-10-04 · 本枚）：**字段面前置判定** —— 同 `cmdModelShow`
	//   （与 `family_code.go` 的 `GAP-20260928-141` 同款）。改前坏字段要**先扫完 scripts/svc/**
	//   并过仓根/声明面前置才报，且 `scripts/svc/` 不在场时会被 `8 BLOCKED` 盖掉用法错。
	//   命中非法 ⇒ 与 `listCmd` 那条**同 kind 同 detail 同退码**（`json_field_unknown` ·
	//   `reportBadField` 逐字同文案）；一个字段都不给 ⇒ 既有 `requireFields`；合法形态 ⇒ 不进。
	if inv.jsonGiven {
		if len(inv.fields) == 0 {
			return requireFields(inv, stderr)
		}
		allowed := map[string]bool{}
		for _, f := range coreDaemonLsFields {
			allowed[f] = true
		}
		for _, f := range inv.fields {
			if !allowed[f] {
				inv.setErr("usage", "json_field_unknown:"+f, fmt.Sprintf("未知字段 %q", f))
				return reportBadField(stderr, inv.path, f)
			}
		}
	}
	root := repoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 列不出本机服务脚本（不给结论 · 退码 8）\n", progName)
		return exitBlocked
	}
	scripts := coreDaemonScripts(root)
	if len(scripts) == 0 {
		inv.setErr("blocked", "svc_dir_absent", "scripts/svc/ 读不到或为空")
		fmt.Fprintf(stderr, "%s: `scripts/svc/` 读不到（或空）⇒ 不给结论（退码 8）\n", progName)
		return exitBlocked
	}
	// 声明面（deploy/服务声明.tsv）—— 用**唯一一处**解析器（与 `core ps` / `doctor` 同源）。
	declPath, derr := svcDeclPath(nil)
	decl := []svcDeclRow{}
	declNote := ""
	if derr != "" {
		declNote = derr
	} else if rows, rerr := loadSvcDecl(declPath); rerr != "" {
		declNote = rerr
	} else {
		decl = rows
	}
	jobs, _ := coreDaemonLaunchdState() // ★B100 只增：只读快照，不启停
	rows := []map[string]string{}
	for _, s := range scripts {
		rel := filepath.Join("scripts", "svc", s)
		row := map[string]string{"name": strings.TrimSuffix(s, ".sh"), "script": rel,
			"declared": "否", "note": ""}
		if r, ok := declaredForScript(decl, rel); ok {
			row["declared"] = "是"
			row["note"] = "声明件 " + r.DeclFile + "（服务名 " + r.Name + " · 归属 " + r.Owner + "）"
		} else {
			switch {
			case declNote != "":
				row["note"] = "声明面读不到（" + declNote + "）⇒ **不给结论**，不是「没声明」"
			default:
				row["note"] = "声明面没点名它 ⇒ 它是**手动脚本**（按 §十五.3 口径只报、不进自动候选）"
			}
		}
		// ★B100 只增：三格（pid / 退出码 / 加载态）—— 只增列、不动既有列、不加启停动作
		lpid, lexit, lload := "-", "-", "无作业"
		if dr, ok := declaredForScript(decl, rel); ok && dr.Kind == "launchd" {
			if v, ok2 := jobs[dr.Name]; ok2 {
				lpid, lexit, lload = v[0], v[1], "已装载"
			} else {
				lload = "未装载"
			}
		}
		row["pid"], row["exit"], row["loaded"] = lpid, lexit, lload
		rows = append(rows, row)
	}
	// ── `--declared`：并给**幽灵段**（与 `doctor` 的「回收候选（幽灵服务）」同源同值）──
	ghostCount := 0
	if inv.declared {
		ghostRows, gerr := ghostProcesses()
		if gerr != "" {
			inv.setErr("blocked", "ghost_unreadable", gerr)
			fmt.Fprintf(stderr, "%s: 幽灵读数拿不到（%s）⇒ 不给结论（退码 8）—— 不硬造一份现值\n", progName, gerr)
			return exitBlocked
		}
		ghostCount = len(ghostRows)
		for _, g := range ghostRows {
			rows = append(rows, map[string]string{
				"name":     g.Name,
				"script":   "-",
				"declared": "否（幽灵）",
				"note":     fmt.Sprintf("pid=%s 起时 %s · %s（与 `zerg doctor` 的「回收候选（幽灵服务）」同源同值）", g.Pid, g.Start, g.Command),
			})
		}
	}
	if inv.declared {
		fmt.Fprintf(stderr, "%s: 幽灵条数 %d（与 doctor 的「回收候选（幽灵服务）」同源同值）· 只读：没杀、没停、没改任何进程\n", progName, ghostCount)
	}
	return listCmd(inv, stdout, stderr, coreDaemonLsFields, rows)
}

// firstLine 取一段文本的首行（错误回显用）。
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
