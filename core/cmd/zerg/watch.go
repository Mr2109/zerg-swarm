// watch.go —— 事件 / 订阅通道（§九 M1 · 调研-M1 条文 `W1`–`W15` · §十二 `P-001`–`P-005`）。
//
// 形态（`W1` · §十二 `P-001` 的推荐）：**`zerg <对象> watch [<id>]`** —— 动作位，不是对象位。
// ⇒ 事件面**只有一个名字**；`zerg <对象> show --follow` **只是转发**到它，不许长出第二条流
// （`W2`：事件域与请求面同源；`P-005`：`watch` / `show --follow` / `--wait` 三者归一）。
//
// 端点（`W12` · §十二 `P-002`）：**单端点 + `Accept` 内容协商**；不认的媒体类型走 **`406` 兜底**
// （不许「什么都能吃」）。流格式（`W4`）：**行分隔 JSON**（ndjson）。
//
// 保留窗口（`W9` · §十二 `P-003`）：**必须标定、不许估值** —— `P-003` 明文「阻塞契约成文」⇒
// 保留窗口的**数值今天不进契约**；契约里只写「取值来自标定」这条规矩。
//
// 退码（`W11`）：加 `130`（人打断）。
//
// ★ 本版状态（如实说）：主控面**今天没有事件端点**（`/api/events` 不存在）⇒ `zerg watch` 出
// **契约声明面 + 不给结论（`2`）**，不假装订阅成功、不拿日志文件当事件流（那是偷偷换源，`O2`）。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// 事件面的媒体类型（单端点 + 内容协商 · `W12`；不认的 ⇒ 406 兜底）。
var watchAccepts = []string{"application/x-ndjson", "application/json"}

// 事件 kind 闭集（`W6`：**六名**，第一版只增不改）。
var watchEventKinds = []string{"started", "progress", "succeeded", "failed", "cancelled", "heartbeat"}

// helpWatch —— `zerg help watch`（§九 M1 的自描述面）。
func helpWatch() string {
	var b strings.Builder
	b.WriteString("事件 / 订阅通道（§九 M1 · 调研-M1 条文 `W1`–`W15`）\n\n")
	b.WriteString("**唯一名字**：`zerg <对象> watch [<id>]`（动作位 · §十二 `P-001` 的推荐）\n")
	b.WriteString("  · `zerg <对象> show --follow` **只是转发**到它 —— 不许两套事件语义（`W2`/`P-005`）。\n")
	b.WriteString("  · `--wait` 是**等这一次做完**，`watch` 是**跟这条流**；两者归一，不许各说一套。\n\n")
	b.WriteString("端点：**单端点 + `Accept` 内容协商**（`W12` · §十二 `P-002`）\n")
	b.WriteString("  认的媒体类型: " + strings.Join(watchAccepts, " · ") + "\n")
	b.WriteString("  不认的 ⇒ **`406` 兜底**（不许「什么都能吃」；本版在客户端侧先判，退码 `2`）。\n")
	b.WriteString("流格式（`W4`）：**行分隔 JSON**（一行一事件）；事件字段**第一版只增不改**（`W5`）。\n\n")
	b.WriteString("事件 kind 闭集（`W6` · 六名）：" + strings.Join(watchEventKinds, " · ") + "\n\n")
	b.WriteString("四条不许含糊的规矩：\n")
	b.WriteString("  ① 先拉一次全量、再订阅增量；事件行必带**单调游标**（`W1`/`W3`）。\n")
	b.WriteString("  ② **缺口绝不静默**（`W8`）：保留窗口外的请求**显式报缺口**（照 k8s 410 / etcd ErrCompacted）。\n")
	b.WriteString("  ③ 无事件时**心跳带游标**（`W7`）—— 「没消息」与「断了」必须可区分。\n")
	b.WriteString("  ④ 断线重连带 `start_revision` 一类续点（`W10`）。\n\n")
	b.WriteString("保留窗口（`W9` · §十二 `P-003`）：**必须标定、不许估值** —— 本契约**不写数值**，\n")
	b.WriteString("只写「取值来自标定」这条规矩；`P-003` 明写它**阻塞**契约成文 ⇒ 标定做完才填。\n\n")
	b.WriteString("退码（`W11`）：人打断 ⇒ `130`（默认只退订、不取消 —— 同 §九 M8）。\n")
	b.WriteString("UI 与 CLI：**不许两套事件语义**（§4.3 `U3`）—— UI 读的就是这一条流。\n\n")
	b.WriteString("本版状态（如实说）：主控面**没有**事件端点（`/api/events` 不存在）⇒ `zerg watch` 出\n")
	b.WriteString("**声明面 + 不给结论（`8` · `kind=blocked`）**；**不**拿 `/tmp` 的日志文件当事件流\n")
	b.WriteString("（那是偷偷换源 · §九 M20 `O2`）。\n")
	return b.String()
}

// cmdWatch —— `zerg watch` 与本族各对象的 `watch` 动作共用这一处（唯一名字 · `W1`）。
func cmdWatch(inv *invocation, stdout, stderr io.Writer) int {
	// ① 内容协商（`W12`）：给了 `--accept` 就判；不认的 ⇒ 406 兜底（客户端侧先拒）
	if inv.acceptWant != "" && !containsStr(watchAccepts, inv.acceptWant) {
		fmt.Fprintf(stderr, "%s: 406 Not Acceptable —— 认不得的媒体类型 %q\n", progName, inv.acceptWant)
		fmt.Fprintf(stderr, "认的类型: %s（单端点 + `Accept` 协商 · §九 M1 `W12`）\n", strings.Join(watchAccepts, " · "))
		inv.setErr("usage", "not_acceptable", "不认的 Accept 媒体类型")
		return exitUsage
	}
	// ② 声明面 + 不给结论（端点今天不在 —— 不许假装订阅成功）
	fmt.Fprint(stdout, helpWatch())
	inv.setErr("blocked", "events_endpoint_absent", "主控面今天没有事件端点（/api/events）")
	fmt.Fprintf(stderr, "%s: 主控面**没有**事件端点 ⇒ 订阅起不来，**不给结论**（退码 8）\n", progName)
	fmt.Fprintf(stderr, "error.kind=blocked · retryable=true · remedy=fix_precondition（端点落地后本命令即通）\n")
	return exitBlocked
}

// cmdTaskShowFollow —— `zerg task show --follow` 的**转发**（不许自己再走一条流 · `W2`/`P-005`）。
func cmdTaskShowFollow(inv *invocation, stdout, stderr io.Writer) int {
	fmt.Fprintf(stderr, "%s: `task show --follow` **只作转发** ⇒ 走 `zerg watch <对象>`（唯一名字 · §九 M1 `W1`/`W2`）\n", progName)
	fwd := &invocation{path: []string{"watch"}, args: inv.args, tty: inv.tty, follow: true, acceptWant: inv.acceptWant}
	return cmdWatch(fwd, stdout, stderr)
}

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// cmdTaskShow —— `zerg task show <id>`（只读）：不给 `--follow` 就把这一条任务投影出来；
// 给了 `--follow` ⇒ **转发**到事件面（唯一名字）而不是自己再走一条流。
func cmdTaskShow(inv *invocation, stdout, stderr io.Writer) int {
	if inv.follow {
		return cmdTaskShowFollow(inv, stdout, stderr)
	}
	if len(inv.args) == 0 {
		fmt.Fprintf(stderr, "%s: `task show` 要一个任务 id\n", progName)
		fmt.Fprintf(stderr, "先看队列: %s task ls\n", progName)
		inv.setErr("usage", "missing_target", "缺任务 id")
		return exitUsage
	}
	want := inv.args[0]
	// ★ T75（2026-11-06）：`task-` 前缀的**无前缀容忍** —— 存量任务 id 形如 `task-<19 位数字>`，
	//   而别处（人面 / 记账 / 派单）常只露出那串数字 ⇒ 只给 19 位数字时**自动补 `task-` 前缀**再比，
	//   并在命中回执里**明说**补了前缀（✗ 静默替人换 id：读的人要能看见「你给的那串被解释成了哪一条」）。
	//   ✗ 不动带前缀这一路：那时 `match == want` ⇒ 命中面 / 判词 / 指路 / 退码一字不变。
	match := want
	if taskBareNumericID(want) {
		match = "task-" + want
	}
	c := newClient()
	var resp jsonObj
	if rc := fetchInv(inv, c, "/api/tasks", &resp, stderr); rc != exitOK {
		return rc
	}
	// GAP-20261029-17：末两格 = 提交来源（`--json` 可点名；旧件出 null）。
	// 账上原生三格（`slice_id` 字符串 · `acceptance` 数组 · `done_evidence` 对象）：`--json` 面**直出**
	// 账上原值（`["a","b"]` 而不是 `"a, b"`）；账上**没有**该键 ⇒ 键在、值 **null** ＋ stderr 一行缺值
	// 告警（`GAP-20261029-06` 老口径：键集不随数据行变 · ✗ 编一个空串冒充「账上是空的」）。
	fields := []string{"id", "status", "model", "machine", "priority", "created_at", "updated_at", "description", "submitter", "submitter_ref", "slice_id", "acceptance", "done_evidence", "kind", "gap_id"}
	// 表头面单列一格 `submitter_text`（旧件写「未迁移」）—— 与 `--json` 的 null 语义分开，互不冒充。
	// 原生三格 **不进**表头：判据是长句数组、证据是嵌套对象，摊进一行表会毁掉可读性（要全值走 `--json`）。
	display := []string{"id", "status", "model", "machine", "priority", "created_at", "updated_at", "description", "submitter_text", "submitter_ref", "kind_text"}
	var row map[string]string
	var raws map[string]string
	for _, it := range asList(resp["tasks"]) {
		o := asObj(it)
		if o == nil || cell(o["id"]) != match {
			continue
		}
		row = project(o, fields)
		taskSubmitterProject(o, row)
		taskKindProject(o, row)
		taskNativeProject(o, row, []string{"slice_id", "acceptance", "done_evidence"})
		raws = rawJSONCells(o, []string{"acceptance", "done_evidence"})
		break
	}
	if row == nil {
		fmt.Fprintf(stderr, "%s: 队列里没有任务 %q\n", progName, want)
		// ★ T69（2026-11-06）：只报「没有」= 零查法 ⇒ 补一行**可照抄**指路。
		//   形状照本仓既有那条（`gap show` 的「看账 : `zerg gap ls`」）：两空格缩进 · 标签 + ` : ` +
		//   反引号命令 + 括注。✗ 不改退码（仍 1）· ✗ 不改上面那句判词。
		fmt.Fprintf(stderr, "  查任务 : `%s task ls`（队列里现有哪些 id · 本命令**只查**不建任务）\n", progName)
		// ★ T75：无前缀那一格另补一句**可照抄**的指路；带前缀一路不打印 ⇒ 与改前逐字节同。
		if match != want {
			fmt.Fprintf(stderr, "  id 需带 task- 前缀（如 task-%s）；或先 %s task ls 拿准 id\n", want, progName)
		}
		inv.setErr("failed", "task_not_found", "队列里没有这个任务 id")
		return exitFail
	}
	if match != want {
		// ★ T75：补了前缀 ⇒ 回执里**点名**（走 stderr；`--json` 的 stdout 一个字节不掺）。
		fmt.Fprintf(stderr, "%s: 已按 %s 命中（你给的是 %q · `task-` 前缀已自动补全）\n", progName, match, want)
	}
	if inv.jsonGiven {
		// `listCmd` 的机器面只吃投影后的文本格 ⇒ 这里自己走一次（仍走 `emitSelected` 这条唯一出口），
		// 只多递一格 raw（直出）；空集分支不存在（row 已找到）。
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		return selectJSONRaw(stdout, stderr, inv, inv.path, inv.fields, row, raws)
	}
	rc := listCmd(inv, stdout, stderr, display, []map[string]string{row})
	// ★ 2026-12-12（P1 · GAP-20261212-06）：人面追加「轨迹」一段 —— 任务跑到哪一步、最后在动
	//   哪个文件。走 `/api/tasks/{id}/activity`（trace 真源的服务端投影）。
	//   口径：只补充、✗ 改退码；无轨迹 ⇒ 明写「无轨迹记录」，✗ 编。
	if rc == exitOK && !inv.jsonGiven {
		printTaskTraceTail(inv, c, match, stdout)
	}
	return rc
}

// printTaskTraceTail —— `task show` 的人面尾段（只读 · 永不改退码）。
func printTaskTraceTail(inv *invocation, c *client, taskID string, stdout io.Writer) {
	var act jsonObj
	if rc := fetchInv(inv, c, "/api/tasks/"+taskID+"/activity", &act, io.Discard); rc != exitOK {
		return
	}
	item := asObj(act["item"])
	if item == nil {
		return
	}
	n := 0
	if v, ok := item["trace_events"].(float64); ok {
		n = int(v)
	}
	if n == 0 {
		if msg := cell(item["trace_error"]); msg != "" {
			fmt.Fprintf(stdout, "轨迹      : 读不了（%s）\n", msg)
			return
		}
		fmt.Fprintf(stdout, "轨迹      : 无轨迹记录（本任务没跑过工具，或早于 trace 落地）\n")
		return
	}
	last := asObj(item["last"])
	if last != nil {
		fmt.Fprintf(stdout, "轨迹      : 最后 %s · %s%s（%s）\n",
			cell(last["at"]), cell(last["tool"]), tracePathSuffix(cell(last["path"])), traceOKText(last))
	}
	if st, ok := item["stale_s"].(float64); ok && st >= 0 {
		fmt.Fprintf(stdout, "轨迹静默  : %d 秒（无新事件）\n", int(st))
	}
	recent := asList(item["recent"])
	for _, r := range recent {
		o := asObj(r)
		if o == nil {
			continue
		}
		fmt.Fprintf(stdout, "  %s  %-10s %s%s\n", cell(o["at"]), cell(o["event"]), cell(o["tool"]), tracePathSuffix(cell(o["path"])))
	}
}

// tracePathSuffix —— 有 path 才拼，✗ 打一个空括号。
func tracePathSuffix(p string) string {
	if p == "" {
		return ""
	}
	return "  " + p
}

// traceOKText —— rc 取得到才写判别，取不到写「（无回执）」。
func traceOKText(o jsonObj) string {
	if v, ok := o["rc"].(float64); ok {
		if v == 0 {
			return " rc=0"
		}
		return fmt.Sprintf(" rc=%d", int(v))
	}
	return "（未执行完）"
}

// rawJSONCells —— 把账上若干格的原生形态（数组/对象/数字/布尔）编成 JSON 片段，供 `--json` 直出。
// 缺键 / `null` / 编不出来 ⇒ **不登记**（走缺值老口径：键在、值 null）；字符串格不在此列（投影面已有文本）。
func rawJSONCells(o jsonObj, fields []string) map[string]string {
	out := map[string]string{}
	for _, f := range fields {
		v, ok := o[f]
		if !ok || v == nil {
			continue
		}
		if _, isStr := v.(string); isStr {
			continue
		}
		b, err := json.Marshal(v)
		if err != nil || !json.Valid(b) {
			continue
		}
		out[f] = string(b)
	}
	return out
}

// taskNativeProject —— 账上原生格（`slice_id`/`acceptance`/`done_evidence`）的**缺键**口径。
//
// 载荷里没有该键（或值为 null）⇒ 把键从行里**摘掉** ⇒ `emitSelected` 对「在册但本行缺值」恒出
// `null` 并在 stderr 报一行缺值（`main.go` 的「登记即认 · 缺值出 null」口径）。
// ✗ 留着 `project()` 填的空串：那会把「账上没这一格」写成 `""`，读的人会当成「账上有、但是空的」——
// 对 `acceptance` 尤其危险（空串像「一条空判据」），等于替账编值。
// 现值照原样留：`slice_id: ""` / `acceptance: []` 都是**账上的真实取值**，不被这里改写。
func taskNativeProject(o jsonObj, row map[string]string, keys []string) {
	for _, k := range keys {
		if v, ok := o[k]; !ok || v == nil {
			delete(row, k)
		}
	}
}

// taskKindProject —— `kind` 任务性质的表头投影（GAP-20261107-02 · 0005）。
//
// 表头面要「未标」而非空串：0005 之前落库的老行 `kind` 列 NULL ⇒ 载荷里没有该键或为空串，
// 人面把空串收成「未标」，有值则原样落（✗ 不拿「未标」冒充一个真实性质值）。
func taskKindProject(o jsonObj, row map[string]string) {
	text := row["kind"]
	if text == "" {
		text = "未标"
	}
	row["kind_text"] = text
}

// taskBareNumericID —— 这串是不是「只给了 id 本体、没给 `task-` 前缀」（T75 的无前缀容忍）。
//
// 形状取定：**恰好 19 位** ASCII 数字（存量 id 的现读形状，例 `1793903624711655000`）。
// ✗ 放宽成「任意长度的纯数字」：短数字串更像人打错的号，替它补前缀会把「打错」伪装成「找到了」。
func taskBareNumericID(s string) bool {
	if len(s) != 19 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
