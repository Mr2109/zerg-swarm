// chat_show_full_all_test.go —— `chat show --full` **真全量**（任务 1793895819134495000 · 2026-11-06）。
//
// 真缺陷（对话面实测）：会话共 22 条，`--full` 仍只回 20 条（缺省上限把它裁了），
// 要 `--limit 22` 才拿得全 ⇒ `--full` 对自己的名字是**假话**。
//
// 本件钉三面（口径：① `--full` = 取消条数上限；② 截断时 `meta.dropped > 0`；
// ③ 不带旗标时行为**不变**：仍缺省 20 条、仍 `truncated:true` + `warnings[]` + `how_to_restore`）：
//
//	① `--full` 条数 == `meta.total`（真返全量，且 `truncated:false` / `meta.dropped:0`）；
//	② 不带旗标（或 `--limit` 小于总条数）⇒ `meta.dropped > 0` 且与 `truncated_detail.dropped_items` 同值；
//	③ 不带旗标时行为不变：20 条上限、`已裁 N 条` 那句、`how_to_restore` 照旧（K-6 同源）。
package main

import (
	"bytes"
	"encoding/json"
	"strconv"
	"testing"
)

// cfaRun —— 直调 `cmdChatShow`：`full` 走 `inv.full`（与解析面同一格），`limit<=0` = 不给 `--limit`。
func cfaRun(t *testing.T, sid string, full bool, limit int, fields []string) (int, string, string) {
	t.Helper()
	inv := &invocation{path: []string{"chat", "show"}, args: []string{sid}, kv: map[string][]string{}}
	inv.full = full
	if limit > 0 {
		inv.kv["--limit"] = []string{strconv.Itoa(limit)}
	}
	if len(fields) > 0 {
		inv.jsonGiven = true
		inv.fields = fields
	}
	var out, errOut bytes.Buffer
	rc := cmdChatShow(inv, &out, &errOut)
	return rc, out.String(), errOut.String()
}

// cfaMetaInt —— 取 `meta.<key>` 的整数真值（缺键即判红：本缺口正是「下游读不到」那一档）。
func cfaMetaInt(t *testing.T, out, key string) int {
	t.Helper()
	env := cssShowDecodeRaw(t, out)
	raw, ok := env.Meta[key]
	if !ok {
		t.Fatalf("`meta.%s` 整键缺席（本命令必须直读这格）· meta=%v", key, env.Meta)
	}
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		t.Fatalf("`meta.%s` 不是整数：%v（原始=%s）", key, err, raw)
	}
	return n
}

// TestChatShowFullFlagReturnsAllMessages —— ① `--full` 真返全量：条数 = `meta.total`。
func TestChatShowFullFlagReturnsAllMessages(t *testing.T) {
	f := cssShowFixtureNew()
	msgs := cssShowStubMany(t, f, 25) // 25 > 缺省 20（修前 `--full` 只回 20）

	rc, out, errOut := cfaRun(t, f.sid, true, 0, []string{"message_id"})
	if rc != exitOK {
		t.Fatalf("`--full` rc=%d（want %d）· stderr=%q", rc, exitOK, errOut)
	}
	env := cssShowDecodeRaw(t, out)
	if len(env.Items) != len(msgs) {
		t.Fatalf("`--full` 只回 %d 条（会话共 %d 条）—— 这就是本缺口：名为全量实为一页", len(env.Items), len(msgs))
	}
	if got := cfaMetaInt(t, out, "total"); got != len(msgs) {
		t.Fatalf("`meta.total` = %d（want %d）", got, len(msgs))
	}
	if got := cfaMetaInt(t, out, "dropped"); got != 0 {
		t.Fatalf("`--full` 真没裁，`meta.dropped` 却 = %d（want 0）", got)
	}
	if env.Trunc {
		t.Fatalf("`--full` 返回了全部 %d 条却仍报 `truncated:true`", len(msgs))
	}
	if _, has := env.Meta["truncated_detail"]; has {
		t.Fatalf("`--full` 没裁却挂了 `meta.truncated_detail`（缺席 ≠ 假值）")
	}
	// 首尾都要在（真全量 ⇒ 保尾砍头不再吃掉头部）。
	var first, last string
	_ = json.Unmarshal(env.Items[0]["message_id"], &first)
	_ = json.Unmarshal(env.Items[len(env.Items)-1]["message_id"], &last)
	if first != strconv.Itoa(msgs[0].ID) || last != strconv.Itoa(msgs[len(msgs)-1].ID) {
		t.Fatalf("全量首尾 = %s..%s（want %d..%d）", first, last, msgs[0].ID, msgs[len(msgs)-1].ID)
	}

	// 成对：显式 `--limit N` + `--full` ⇒ 条数听 `--limit`（各管一格 · ✗ 两旗标打架）。
	rcL, outL, errL := cfaRun(t, f.sid, true, 3, []string{"message_id"})
	if rcL != exitOK {
		t.Fatalf("`--limit 3 --full` rc=%d（want %d）· stderr=%q", rcL, exitOK, errL)
	}
	envL := cssShowDecodeRaw(t, outL)
	if len(envL.Items) != 3 {
		t.Fatalf("`--limit 3 --full` 回了 %d 条（want 3 —— 显式数说了算）", len(envL.Items))
	}
	if !envL.Trunc || cfaMetaInt(t, outL, "dropped") != len(msgs)-3 {
		t.Fatalf("`--limit 3 --full` 裁了却没自报：truncated=%v dropped=%d（want true/%d）",
			envL.Trunc, cfaMetaInt(t, outL, "dropped"), len(msgs)-3)
	}
}

// TestChatShowTruncationReportsDropped —— ② 真裁 ⇒ `meta.dropped > 0`，且与明细同源同值。
func TestChatShowTruncationReportsDropped(t *testing.T) {
	f := cssShowFixtureNew()
	msgs := cssShowStubMany(t, f, 25)

	rc, out, errOut := cfaRun(t, f.sid, false, 0, []string{"message_id"}) // 不带旗标 = 缺省 20
	if rc != exitOK {
		t.Fatalf("缺省档 rc=%d（want %d）· stderr=%q", rc, exitOK, errOut)
	}
	env := cssShowDecodeRaw(t, out)
	dropped := cfaMetaInt(t, out, "dropped")
	if dropped <= 0 {
		t.Fatalf("裁了 %d 条却 `meta.dropped` = %d（want >0 —— stdout 直读这一格是本任务的落点）",
			len(msgs)-len(env.Items), dropped)
	}
	if want := len(msgs) - chatWindowLimitDefault; dropped != want {
		t.Fatalf("`meta.dropped` = %d（want %d = 总条数 − 缺省 %d）", dropped, want, chatWindowLimitDefault)
	}
	if got := cfaMetaInt(t, out, "total"); got != len(msgs) {
		t.Fatalf("`meta.total` = %d（want %d）", got, len(msgs))
	}
	var detail map[string]int
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(env.Meta["truncated_detail"], &raw); err != nil {
		t.Fatalf("`truncated_detail` 不是对象：%v", err)
	}
	detail = map[string]int{}
	for _, k := range []string{"kept_items", "dropped_items", "total_items"} {
		var n int
		_ = json.Unmarshal(raw[k], &n)
		detail[k] = n
	}
	if detail["dropped_items"] != dropped {
		t.Fatalf("`meta.dropped`=%d 与 `truncated_detail.dropped_items`=%d 不同源（K-6）", dropped, detail["dropped_items"])
	}
	if detail["kept_items"]+detail["dropped_items"] != detail["total_items"] {
		t.Fatalf("三数不自校：%d + %d ≠ %d", detail["kept_items"], detail["dropped_items"], detail["total_items"])
	}
}

// TestChatShowDefaultBehaviorUnchanged —— ③ 不带旗标：行为不变（20 条 / `已裁 N 条` / 续读命令照旧）。
func TestChatShowDefaultBehaviorUnchanged(t *testing.T) {
	f := cssShowFixtureNew()
	msgs := cssShowStubMany(t, f, 25)

	rc, out, errOut := cfaRun(t, f.sid, false, 0, []string{"message_id"})
	if rc != exitOK {
		t.Fatalf("缺省档 rc=%d（want %d）· stderr=%q", rc, exitOK, errOut)
	}
	env := cssShowDecodeRaw(t, out)
	if len(env.Items) != chatWindowLimitDefault {
		t.Fatalf("缺省档 %d 条（want %d —— 缺省上限不许被本修顺手动）", len(env.Items), chatWindowLimitDefault)
	}
	if !env.Trunc {
		t.Fatalf("缺省档裁了却报 `truncated:false`")
	}
	wantWarn := "已裁 " + strconv.Itoa(len(msgs)-chatWindowLimitDefault) + " 条"
	if len(env.Warnings) != 1 || env.Warnings[0] != wantWarn {
		t.Fatalf("`warnings` = %v（want 逐字 [%q]）", env.Warnings, wantWarn)
	}
	var restore string
	if err := json.Unmarshal(env.Meta["how_to_restore"], &restore); err != nil {
		t.Fatalf("缺省档裁了却没有 `meta.how_to_restore`：%v", err)
	}
	if want := "zerg chat show " + f.sid + " --limit " + strconv.Itoa(len(msgs)); restore != want {
		t.Fatalf("`how_to_restore` = %q（want %q —— 续读命令口径不动）", restore, want)
	}
	// 小会话（3 条 ≤ 缺省 20）⇒ 一条没裁：`dropped:0`、三处全缺席、退码 0。
	f2 := cssShowFixtureNew()
	cssShowStubMany(t, f2, 3)
	rc2, out2, err2 := cfaRun(t, f2.sid, false, 0, []string{"message_id"})
	if rc2 != exitOK {
		t.Fatalf("小会话 rc=%d（want %d）· stderr=%q", rc2, exitOK, err2)
	}
	env2 := cssShowDecodeRaw(t, out2)
	if len(env2.Items) != 3 || env2.Trunc {
		t.Fatalf("小会话 items=%d truncated=%v（want 3/false）", len(env2.Items), env2.Trunc)
	}
	if got := cfaMetaInt(t, out2, "dropped"); got != 0 {
		t.Fatalf("小会话 `meta.dropped` = %d（want 0）", got)
	}
	if _, has := env2.Meta["truncated_detail"]; has {
		t.Fatalf("小会话没裁却挂了 `truncated_detail`")
	}
	if _, has := env2.Meta["how_to_restore"]; has {
		t.Fatalf("小会话没裁却挂了 `how_to_restore`")
	}
	if len(env2.Warnings) != 0 {
		t.Fatalf("小会话没裁却有 warnings=%v", env2.Warnings)
	}
}
