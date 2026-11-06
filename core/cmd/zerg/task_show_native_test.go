package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// taskShowNativeFixture —— 三笔任务，专验 `task show --json` 的三个**账上原生格**：
//   - `native-1`：三格齐全（`slice_id` 字符串 · `acceptance` 数组 · `done_evidence` 嵌套对象）；
//   - `bare-1`：三格**一个都没有**（真机老账的形状 —— 账上确实没有这一格）；
//   - `empty-1`：键在、值是账上的真实空值（`slice_id: ""` · `acceptance: []`）⇒ 照原样出，✗ 折成 null。
const taskShowNativeFixture = `{"tasks":[` +
	`{"id":"native-1","status":"queued","description":"带原生三格","slice_id":"ui",` +
	`"acceptance":["跑 zerg task show native-1 看到 status","面板里能实时看到工具调用"],` +
	`"done_evidence":{"kind":"manual","anchor":"weak","after":{"cmd":"zerg config reload --dry-run","rc":0}}},` +
	`{"id":"bare-1","status":"queued","description":"账上没有这三格"},` +
	`{"id":"empty-1","status":"queued","description":"键在值空","slice_id":"","acceptance":[]},` +
	`{"id":"task-1793903624711655000","status":"queued","description":"无前缀容忍夹具"}]}`

// taskShowNativeMaster —— 只认 `/api/tasks` 的隔离主控（与 submitter 那套同形，✗ 不碰真主控）。
func taskShowNativeMaster(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZERG_STATE_DIR", home+"/.zerg/state")
	mux := http.NewServeMux()
	mux.HandleFunc("/api/tasks", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, taskShowNativeFixture)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	t.Setenv("ZERG_PORT", strings.TrimPrefix(srv.URL, "http://127.0.0.1:"))
}

// taskShowNativeItem —— 跑一条 `task show` 并取回唯一一项的**原始 JSON 值**（不是解出来的 Go 值：
// 本用例要看的是「账上形态」有没有被改写 —— 数组别被摊成字符串、缺键别被编成空串）。
func taskShowNativeItem(t *testing.T, args ...string) (map[string]json.RawMessage, string, string, int) {
	t.Helper()
	var out, errb strings.Builder
	rc := RunForTest(append([]string{"task", "show"}, args...), &out, &errb)
	if rc != 0 {
		return nil, out.String(), errb.String(), rc
	}
	var env struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal([]byte(out.String()), &env); err != nil {
		t.Fatalf("包封不是合法 JSON: %v · %s", err, out.String())
	}
	if len(env.Items) != 1 {
		t.Fatalf("应 1 项，实得 %d · %s", len(env.Items), out.String())
	}
	return env.Items[0], out.String(), errb.String(), rc
}

// TestTaskShowJSON_AcceptanceDirectOut —— 判据①：账上有该键 ⇒ rc=0 且**直出原值**。
// `acceptance` 必须是 JSON 数组（✗ `"a;b"` 那种摊平串）；`slice_id` 是字符串；`done_evidence` 是对象。
func TestTaskShowJSON_AcceptanceDirectOut(t *testing.T) {
	taskShowNativeMaster(t)

	item, out, errb, _ := taskShowNativeItem(t, "native-1", "--json", "slice_id,acceptance,done_evidence")
	if got := string(item["slice_id"]); got != `"ui"` {
		t.Fatalf("slice_id 应直出 \"ui\"，实得 %q · %s", got, out)
	}
	var acc []string
	if err := json.Unmarshal(item["acceptance"], &acc); err != nil {
		t.Fatalf("acceptance 应是 JSON 数组（✗ 摊平串）：%v · 实得 %s · %s", err, string(item["acceptance"]), out)
	}
	if len(acc) != 2 || !strings.Contains(acc[0], "task show native-1") {
		t.Fatalf("acceptance 应逐条原值，实得 %v", acc)
	}
	var ev map[string]any
	if err := json.Unmarshal(item["done_evidence"], &ev); err != nil {
		t.Fatalf("done_evidence 应是 JSON 对象：%v · 实得 %s", err, string(item["done_evidence"]))
	}
	if ev["kind"] != "manual" {
		t.Fatalf("done_evidence 应保留账上嵌套结构，实得 %v", ev)
	}
	if strings.Contains(errb, "缺值") {
		t.Fatalf("三格齐全时不该报缺值，stderr=%s", errb)
	}
}

// TestTaskShowJSON_NoKeyIsNull —— 判据②：账上**没有**该键 ⇒ 键在、值 `null`（✗ 编 `""`），
// 并在 stderr 报一行缺值告警（口径写进 `task show --help`：无该键 ⇒ null）。
func TestTaskShowJSON_NoKeyIsNull(t *testing.T) {
	taskShowNativeMaster(t)

	item, out, errb, _ := taskShowNativeItem(t, "bare-1", "--json", "slice_id,acceptance,done_evidence")
	for _, f := range []string{"slice_id", "acceptance", "done_evidence"} {
		raw, ok := item[f]
		if !ok {
			t.Fatalf("%s 缺失时键必须在（值 null），实得整个键没有 · %s", f, out)
		}
		if string(raw) != "null" {
			t.Fatalf("%s 缺失时应为 null（✗ 空串），实得 %s", f, string(raw))
		}
	}
	if !strings.Contains(errb, "缺值") || !strings.Contains(errb, "acceptance") {
		t.Fatalf("缺值必须在 stderr 出声并点名字段，实得 stderr=%q", errb)
	}
}

// TestTaskShowJSON_EmptyValueStays —— 键在、值是账上的空值（`""` / `[]`）⇒ **照原样**出：
// 「账上是空的」与「账上没这一格」是两件事，✗ 合并成一档。
func TestTaskShowJSON_EmptyValueStays(t *testing.T) {
	taskShowNativeMaster(t)

	item, out, _, _ := taskShowNativeItem(t, "empty-1", "--json", "slice_id,acceptance")
	if got := string(item["slice_id"]); got != `""` {
		t.Fatalf("账上 slice_id=\"\" 应原样出 \"\"，实得 %q · %s", got, out)
	}
	if got := string(item["acceptance"]); got != "[]" {
		t.Fatalf("账上 acceptance=[] 应原样出 []，实得 %q · %s", got, out)
	}
}

// TestTaskShowJSON_FieldTypoFailsClosed —— 判据③：拼错字段 ⇒ rc=2，且合法字段表里**点名**
// 真正在册的三格（✗ 悄悄当成空集/全量返回）。
func TestTaskShowJSON_FieldTypoFailsClosed(t *testing.T) {
	taskShowNativeMaster(t)

	var out, errb strings.Builder
	rc := RunForTest([]string{"task", "show", "native-1", "--json", "acceptence"}, &out, &errb)
	if rc != 2 {
		t.Fatalf("未知字段应 rc=2，实得 %d · stdout=%s · stderr=%s", rc, out.String(), errb.String())
	}
	if out.Len() != 0 {
		t.Fatalf("rc=2 时 stdout 必须 0 字节（✗ 掺半截包封），实得 %s", out.String())
	}
	for _, want := range []string{`未知字段 "acceptence"`, "slice_id", "acceptance", "done_evidence"} {
		if !strings.Contains(errb.String(), want) {
			t.Fatalf("stderr 应含 %q（点名合法字段），实得 %s", want, errb.String())
		}
	}
}

// TestTaskShowNotFoundHasPointer —— T69（2026-11-06）：`task show <不存在 id>` rc=1 时不许只说
// 「队列里没有任务」（零查法）—— 要补一行**可照抄**的指路：`查任务 : zerg task ls`。
// 形状照本仓既有那条（`gap show` 的「看账 : `zerg gap ls`」）：两空格缩进 + 标签 + ` : ` + 反引号命令。
// 退码与上面那句判词**一字不动**（仍 1）—— 本笔只加指路，不改判据。
func TestTaskShowNotFoundHasPointer(t *testing.T) {
	taskShowNativeMaster(t)

	var out, errb strings.Builder
	rc := RunForTest([]string{"task", "show", "task-1793000000000000999"}, &out, &errb)
	if rc != 1 {
		t.Fatalf("队列里没有该 id ⇒ 仍应 rc=1，实得 %d · stderr=%s", rc, errb.String())
	}
	if !strings.Contains(errb.String(), "队列里没有任务") {
		t.Fatalf("原判词不见了：%s", errb.String())
	}
	if !strings.Contains(errb.String(), "查任务 : `zerg task ls`") {
		t.Fatalf("缺可照抄指路「查任务 : `zerg task ls`」：%s", errb.String())
	}
	if out.Len() != 0 {
		t.Fatalf("rc=1 时 stdout 必须 0 字节，实得 %s", out.String())
	}
}

// TestTaskShowBareNumericIDPrefixFilled —— T75 ①：只给 19 位数字（✗ 不带 `task-`）⇒ 自动补前缀命中，
// 且回执（stderr）**明说**「已按 task-<id> 命中」（✗ 静默替人换 id）；`--json` 的 stdout 仍是一份干净包封。
func TestTaskShowBareNumericIDPrefixFilled(t *testing.T) {
	taskShowNativeMaster(t)

	const bare = "1793903624711655000"
	item, out, errb, rc := taskShowNativeItem(t, bare, "--json", "id,status")
	if rc != 0 {
		t.Fatalf("无前缀 19 位 id 应命中（rc=0），实得 %d · stderr=%s", rc, errb)
	}
	if got := string(item["id"]); got != `"task-`+bare+`"` {
		t.Fatalf("应命中 task-%s，实得 %s · %s", bare, got, out)
	}
	if !strings.Contains(errb, "已按 task-"+bare+" 命中") {
		t.Fatalf("回执必须明说补了前缀（「已按 task-%s 命中」），实得 stderr=%q", bare, errb)
	}
}

// TestTaskShowBareNumericIDMissPointsPrefix —— T75 ②：无前缀且队列里没有这一条 ⇒ rc 仍 1，
// 指路里**点名** `task-` 前缀（可照抄）；原判词与「查任务」指路一字不动。
func TestTaskShowBareNumericIDMissPointsPrefix(t *testing.T) {
	taskShowNativeMaster(t)

	const raw = "1793000000000000888"
	var out, errb strings.Builder
	rc := RunForTest([]string{"task", "show", raw}, &out, &errb)
	if rc != 1 {
		t.Fatalf("无前缀 + 队列里没有 ⇒ 仍应 rc=1，实得 %d · stderr=%s", rc, errb.String())
	}
	for _, want := range []string{"队列里没有任务", "查任务 : `zerg task ls`", "id 需带 task- 前缀", "task-" + raw} {
		if !strings.Contains(errb.String(), want) {
			t.Fatalf("stderr 应含 %q，实得 %s", want, errb.String())
		}
	}
	if out.Len() != 0 {
		t.Fatalf("rc=1 时 stdout 必须 0 字节，实得 %s", out.String())
	}
}

// TestTaskShowPrefixedUnchanged —— T75 ③：带前缀这一路**逐字节不变**（与无前缀命中的 stdout 是同一份投影；
// stderr 不出现补前缀回执）。本格就是「改前 = 改后」的对拍位。
func TestTaskShowPrefixedUnchanged(t *testing.T) {
	taskShowNativeMaster(t)

	const bare = "1793903624711655000"
	_, outPrefix, errPrefix, rc := taskShowNativeItem(t, "task-"+bare, "--json", "id,status")
	if rc != 0 {
		t.Fatalf("带前缀命中应 rc=0，实得 %d · stderr=%s", rc, errPrefix)
	}
	if !strings.Contains(outPrefix, `"id":"task-`+bare+`"`) {
		t.Fatalf("带前缀应命中同一行 task-%s，实得 %s", bare, outPrefix)
	}
	_, outBare, _, _ := taskShowNativeItem(t, bare, "--json", "id,status")
	// `idempotency_key` 由 argv 派生（无前缀 / 带前缀本就该不同）⇒ 比投影前先掩掉它，其余逐字节。
	if taskShowMaskIdem(outPrefix) != taskShowMaskIdem(outBare) {
		t.Fatalf("带前缀的 stdout 应与无前缀命中逐字节同（掩掉 argv 派生的 idempotency_key）：\n带前缀=%q\n无前缀=%q",
			outPrefix, outBare)
	}
	if strings.Contains(errPrefix, "已按") || strings.Contains(errPrefix, "前缀已自动补全") {
		t.Fatalf("带前缀一路不该出补前缀回执，实得 stderr=%q", errPrefix)
	}
}

// taskShowMaskIdem —— 把包封里 `idempotency_key` 的值掩成占位符（该格由 argv 派生，
// 无前缀 / 带前缀两次调用本来就不同 ⇒ 它不属「投影面」；其余字节要能逐字比）。
func taskShowMaskIdem(s string) string {
	const k = `"idempotency_key":"`
	i := strings.Index(s, k)
	if i < 0 {
		return s
	}
	rest := s[i+len(k):]
	j := strings.Index(rest, `"`)
	if j < 0 {
		return s
	}
	return s[:i+len(k)] + "<argv>" + rest[j:]
}
