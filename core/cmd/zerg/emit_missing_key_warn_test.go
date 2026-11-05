package main

// emit_missing_key_warn_test.go —— 缺口 `GAP-20261029-06` 的牙：`--json` 出口对「在册但本行缺键」
// **不许静默消失**。修前调用方只拿到 `{}`（实例：`zerg chat show --window 1083 --json role,content`
// ⇒ `items:[{}]`）—— 不报错、不补空串、也不给 warning ⇒「未知键严、缺键哑」。
//
// 口径三句，每句一条牙：
//
//	① 键**恒在**、值**裸 `null`**（✗ 整键略去 · ✗ 落 `""`/`0` ——「没有」与「是空」不许混形）；
//	② 真缺了格 ⇒ **stderr 一行**汇总（字段序 = 用户给的序 · 次数与行数同源），stdout 仍是一条合法包封
//	   （✗ 掺非 JSON 行、✗ 逐行逐格刷屏）；
//	③ 退码**不变**（缺值 ⇒ 0 · 未知字段仍 ⇒ 2）—— 告警不是错误，也✗ 用告警冒充错误。
//
// 负控（成对，防「恒绿」）：全有值 ⇒ stderr 一个字都没有 · 空行集 ⇒ 无告警 · 未知字段 ⇒ 2 且**无**包封 ·
// 值**是空串** ⇒ **不算缺值**（✗ 把空串当缺、✗ 把缺当空串）。

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// emwRun —— 直调 `emitSelected`（`--json` 的唯一出口实现），给出关心的三面。
func emwRun(t *testing.T, path, fields []string, rows []map[string]string) (int, string, string) {
	t.Helper()
	inv := &invocation{path: path, jsonGiven: true, fields: fields, kv: map[string][]string{}}
	var out, errb bytes.Buffer
	rc := emitSelected(&out, &errb, inv, path, fields, rows)
	return rc, out.String(), errb.String()
}

// emwItems —— 解包封（值留 `json.RawMessage`：只有它分得清 `null` 与 `""`）。
func emwItems(t *testing.T, stdout string) []map[string]json.RawMessage {
	t.Helper()
	var env struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &env); err != nil {
		t.Fatalf("`--json` 输出不是合法 JSON：%v\n原文：%q", err, stdout)
	}
	return env.Items
}

// emwLines —— stderr 的有效行（去尾空行后逐行）。
func emwLines(s string) []string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// TestEmitMissingKeyWarnsAndNulls —— 正控：缺键 ⇒ 键在、值 null、stderr 恰好一行且点名缺格。
func TestEmitMissingKeyWarnsAndNulls(t *testing.T) {
	fields := []string{"machine", "gpu_pct", "fit"}
	rows := []map[string]string{
		{"machine": "Mr2109", "gpu_pct": "0", "fit": "ok"},
		{"machine": "edge-node"},                 // 缺 2 格
		{"machine": "x4", "gpu_pct": "9"}, // 缺 1 格
	}

	rc, out, errs := emwRun(t, []string{"resource", "ledger"}, fields, rows)
	if rc != exitOK {
		t.Fatalf("rc=%d（要 %d —— 缺值是合法结果，不许报错）· stderr=%q", rc, exitOK, errs)
	}

	items := emwItems(t, out)
	if len(items) != len(rows) {
		t.Fatalf("items=%d（要 %d）\n%s", len(items), len(rows), out)
	}

	// ① 键恒在、值裸 null；有值的格一个字符都不许变。
	for i, it := range items {
		if len(it) != len(fields) {
			t.Fatalf("items[%d] 键数 = %d（要 %d —— 请求了几格就出几格，✗ 随数据行变）· 本格=%v",
				i, len(it), len(fields), it)
		}
		for _, f := range fields {
			raw, has := it[f]
			if !has {
				t.Fatalf("items[%d] **整键缺 %q**（在册字段缺值要写 null，这正是本缺口的形态）· 本格=%v",
					i, f, it)
			}
			_, present := rows[i][f]
			if !present {
				if string(raw) != "null" {
					t.Fatalf("items[%d][%q] = %s（要裸 null：✗ 整键略去 · ✗ \"\" · ✗ 0）", i, f, raw)
				}
				continue
			}
			want, _ := json.Marshal(rows[i][f])
			if string(raw) != string(want) {
				t.Fatalf("items[%d][%q] = %s（有值的格不许动，要 %s）", i, f, raw, want)
			}
		}
	}

	// ② stderr **恰好一行**（✗ 逐行逐格刷屏），且按用户给的字段序点名 + 带行数。
	lines := emwLines(errs)
	if len(lines) != 1 {
		t.Fatalf("stderr 应恰好 1 行，实得 %d 行：%q", len(lines), errs)
	}
	wantBits := []string{"gpu_pct（1/3 行）", "fit（2/3 行）", "null", "不改退码"}
	for _, w := range wantBits {
		if !strings.Contains(lines[0], w) {
			t.Fatalf("stderr 缺 %q：%q", w, lines[0])
		}
	}
	// 字段序 = 用户给的序（gpu_pct 在 fit 之前）；`machine` 一格不缺 ⇒ 不许被点名。
	if gi, fi := strings.Index(lines[0], "gpu_pct"), strings.Index(lines[0], "fit"); gi < 0 || fi < 0 || gi > fi {
		t.Fatalf("字段序不是用户给的序（gpu_pct 应在 fit 之前）：%q", lines[0])
	}
	if strings.Contains(lines[0], "machine（") {
		t.Fatalf("一格不缺的 machine 被点名了（告警不许编造）：%q", lines[0])
	}
	// stdout 仍是**一条**合法 JSON（告警不许掺进机读面）。
	if n := strings.Count(strings.TrimSpace(out), "\n"); n != 0 {
		t.Fatalf("stdout 不止一行（机读面必须是单条包封）：%q", out)
	}
}

// TestEmitFullyPopulatedRowsStaySilent —— 负控①：全有值 ⇒ stderr 一个字都不许多（防「恒告警」）。
func TestEmitFullyPopulatedRowsStaySilent(t *testing.T) {
	fields := []string{"machine", "gpu_pct"}
	rows := []map[string]string{
		{"machine": "Mr2109", "gpu_pct": "0"},
		{"machine": "edge-node", "gpu_pct": "97"},
	}
	rc, out, errs := emwRun(t, []string{"resource", "ledger"}, fields, rows)
	if rc != exitOK {
		t.Fatalf("rc=%d · stderr=%q", rc, errs)
	}
	if errs != "" {
		t.Fatalf("一格不缺却打告警（噪声化 ⇒ 又回到静默）：%q", errs)
	}
	if n := len(emwItems(t, out)); n != len(rows) {
		t.Fatalf("items=%d（要 %d）", n, len(rows))
	}
}

// TestEmitEmptyRowSetStaysSilent —— 负控②：空行集 ⇒ `items:[]`、无告警（✗ 无数据也报缺格）。
func TestEmitEmptyRowSetStaysSilent(t *testing.T) {
	fields := []string{"machine", "fit"}
	rc, out, errs := emwRun(t, []string{"resource", "ledger"}, fields, nil)
	if rc != exitOK {
		t.Fatalf("rc=%d · stderr=%q", rc, errs)
	}
	if errs != "" {
		t.Fatalf("空行集却打告警：%q", errs)
	}
	if !strings.Contains(out, `"items":[]`) {
		t.Fatalf("空行集的 items 必须是逐字 []：%s", out)
	}
}

// TestEmitDoubleColumnRowStaysSilent —— 负控③：**值是空串** ≠ 缺值（键在、值 "" 且**无**告警）。
func TestEmitDoubleColumnRowStaysSilent(t *testing.T) {
	fields := []string{"machine", "fit"}
	rows := []map[string]string{{"machine": "Mr2109", "fit": ""}}
	rc, out, errs := emwRun(t, []string{"resource", "ledger"}, fields, rows)
	if rc != exitOK {
		t.Fatalf("rc=%d · stderr=%q", rc, errs)
	}
	if errs != "" {
		t.Fatalf("值是空串不是缺值，却打了缺格告警：%q", errs)
	}
	items := emwItems(t, out)
	if got := string(items[0]["fit"]); got != `""` {
		t.Fatalf(`fit = %s（要 "" —— 「有值且为空」不许写成 null）`, got)
	}
}

// TestEmitUnknownFieldStillUsageAndSilent —— 负控④：未知字段 ⇒ rc=2、点名、**零包封**（告警不许掩盖用法错）。
func TestEmitUnknownFieldStillUsageAndSilent(t *testing.T) {
	rc, out, errs := emwRun(t, []string{"resource", "ledger"}, []string{"nosuchfield"},
		[]map[string]string{{"machine": "Mr2109"}})
	if rc != exitUsage {
		t.Fatalf("未知字段 rc=%d（要 %d）· stdout=%q", rc, exitUsage, out)
	}
	if out != "" {
		t.Fatalf("未知字段却出了半截包封：%q", out)
	}
	if !strings.Contains(errs, "nosuchfield") {
		t.Fatalf("stderr 没点名字段：%q", errs)
	}
	if strings.Contains(errs, "缺值") {
		t.Fatalf("未知字段被说成「缺值」（两种病不许混形）：%q", errs)
	}
}

// TestJSONRowsAllOutletsWarn — 「同族所有 `--json` 出口共用」的牙（动态 + 静态两条）：
//
//	动态：共用渲染口 `emitJSONRows` 自己就要告警（那四处自建 `objs` 循环改走它之后同一条台词）；
//	静态：`marshalObjectRegistered(` 只许出现在 `main.go`（出口实现处）—— 别处再自建一份 = 又回到「有的出口哑」。
func TestJSONRowsAllOutletsWarn(t *testing.T) {
	cmd := &command{path: []string{"probe"}, kind: "Probe", fields: []string{"a", "b"}}
	inv := &invocation{path: cmd.path, jsonGiven: true, fields: cmd.fields, kv: map[string][]string{}}
	var out, errb bytes.Buffer
	emitJSONRows(&out, &errb, inv, cmd, cmd.fields, []map[string]string{{"a": "1"}})
	if rc := strings.Count(errb.String(), "\n"); rc != 1 {
		t.Fatalf("共用口应打 1 行告警，实得 %d：%q", rc, errb.String())
	}
	if !strings.Contains(errb.String(), "b（1/1 行）") {
		t.Fatalf("共用口没点名缺格 b：%q", errb.String())
	}
	items := emwItems(t, out.String())
	if string(items[0]["b"]) != "null" {
		t.Fatalf("共用口 b = %s（要 null）", items[0]["b"])
	}

	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("列包内件失败：%v", err)
	}
	offenders := []string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "main.go" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("读 %s 失败：%v", f, err)
		}
		if strings.Contains(string(b), "marshalObjectRegistered(") {
			offenders = append(offenders, f)
		}
	}
	if len(offenders) > 0 {
		t.Fatalf("这些件自建了 `--json` 逐行投影（✗ —— 缺格告警会漏，必须走 `emitJSONRows`）：%v", offenders)
	}
}

// TestChatShowWindowMissingFieldWarns —— 缺口**实例**回归：`chat show --window 1083 --json role,content`
// 修前只出 `items:[{}]`；现在 `content` 是真正文、`role` 是裸 null，且 stderr 一行点名 role。
func TestChatShowWindowMissingFieldWarns(t *testing.T) {
	f := cssShowFixtureNew()
	cssShowStub(t, f)

	rc, out, errs := cssShowRun(t, f.sid, false, "1083", []string{"role", "content"})
	if rc != exitOK {
		t.Fatalf("rc=%d（要 %d）· stderr=%q", rc, exitOK, errs)
	}
	items := emwItems(t, out)
	if len(items) != 1 {
		t.Fatalf("items=%d（窗口端点只回一整块）· 原文=%q", len(items), out)
	}
	if len(items[0]) != 2 {
		t.Fatalf("键集 = %v（要 role,content 两格 —— ✗ items:[{}]）", items[0])
	}
	if got := string(items[0]["role"]); got != "null" {
		t.Fatalf("role = %s（窗口面没有 role 这一格 ⇒ 要裸 null）", got)
	}
	var content string
	if err := json.Unmarshal(items[0]["content"], &content); err != nil || content != f.windowBlk {
		t.Fatalf("content 不是窗口正文（err=%v · %d 字节 / want %d 字节）", err, len(content), len(f.windowBlk))
	}
	lines := emwLines(errs)
	if len(lines) != 1 || !strings.Contains(lines[0], "role（1/1 行）") {
		t.Fatalf("stderr 应恰好一行并点名 role，实得 %q", errs)
	}
	if strings.Contains(lines[0], "content（") {
		t.Fatalf("content 有真值却被点名：%q", lines[0])
	}
}

// TestEmitMissingWarnJudgePair —— 告警台的**成对负控**：同一份行的缺格计数换成「全有值」⇒ 台词必须整个消失
// （证明上面那些 `Contains` 不是因为「恒打一行」才过的）。
func TestEmitMissingWarnJudgePair(t *testing.T) {
	fields := []string{"a", "b"}
	for _, c := range []struct {
		name string
		rows []map[string]string
		want bool
	}{
		{"两行都缺 b", []map[string]string{{"a": "1"}, {"a": "2"}}, true},
		{"两行都齐", []map[string]string{{"a": "1", "b": "2"}}, false},
	} {
		var errb bytes.Buffer
		emitMissingFieldWarn(&errb, fields, emwCountFields(fields, c.rows), len(c.rows))
		if got := errb.Len() > 0; got != c.want {
			t.Fatalf("[%s] 告警存在 = %v（要 %v）· stderr=%q", c.name, got, c.want, errb.String())
		}
		if c.want {
			if n := strings.Count(errb.String(), "\n"); n != 1 {
				t.Fatalf("[%s] 告警行数 = %d（要 1）", c.name, n)
			}
			if want := fmt.Sprintf("b（2/%d 行）", len(c.rows)); !strings.Contains(errb.String(), want) {
				t.Fatalf("[%s] 台词缺 %q：%q", c.name, want, errb.String())
			}
		}
	}
}

// emwCountFields —— 与出口同口径的缺格计数（字段 → 无值行数）。
func emwCountFields(fields []string, rows []map[string]string) map[string]int {
	m := make(map[string]int, len(fields))
	for _, row := range rows {
		for _, f := range fields {
			if _, ok := row[f]; !ok {
				m[f]++
			}
		}
	}
	return m
}
