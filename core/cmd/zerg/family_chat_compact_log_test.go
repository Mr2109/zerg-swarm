// family_chat_compact_log_test.go —— 压缩·04 的 ③：`zerg chat compact-log` **三态退码**（只读面）。
//
//	① 会话存在、有快照  ⇒ rc=0，按时间序逐行（字段与服务端一一对应）
//	② 会话存在、0 行    ⇒ rc=0，**空表 + 一句提示**（「没压过」不是错误 —— 与 ③ 必须可分）
//	③ 会话不存在        ⇒ rc=8（not_found 档，与 `chat model` 同口径）
//
// 桩主控按真端点形状回包（`GET /api/chat/sessions/{id}/compact-log`），并把 404 走同一条
// 错误通道 —— 这样「CLI 把 404 映射成 8」这件事才真的被跑到，而不是测了一个假分支。
package main

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

const (
	cslogSIDHas   = "chat_20261105_010101_ab01cd"
	cslogSIDEmpty = "chat_20261105_010102_ab02cd"
	cslogSIDGone  = "chat_20261105_010103_ab03cd"
)

// cslogStub —— 起桩主控并指向 `ZERG_PORT`。
func cslogStub(t *testing.T) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/chat/sessions/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		// 第二模（压缩·07）：只读盘点 —— 计数口径与真 handler 一致
		if r.URL.Query().Get("redact-inventory") == "1" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"scanned": 2, "sessions": 1, "hit_rows": 1, "clean_rows": 1,
				"hits": map[string]int{"token": 1, "home": 1, "email": 1}, "total": 3,
			})
			return
		}
		if !strings.HasSuffix(path, "/compact-log") {
			http.Error(w, `{"error":"unexpected path"}`, http.StatusNotFound)
			return
		}
		sid := strings.TrimSuffix(strings.TrimPrefix(path, "/api/chat/sessions/"), "/compact-log")
		switch sid {
		case cslogSIDHas:
			// 刻意 old→new 排好（服务端 `ORDER BY at, id`）——CLI **不许**重排。
			_ = json.NewEncoder(w).Encode(map[string]any{
				"session_id": sid,
				"count":      2,
				"items": []map[string]any{
					{
						"id": 11, "session_id": sid, "at": 1800000000.0, "trigger_reason": "token_budget",
						"pre_fingerprint": strings.Repeat("a", 64), "pre_message_count": 30,
						"dropped_ids": []int64{4, 5, 6}, "dropped_count": 3,
						"kept_tail_from_id": 7, "summary_row_id": 31,
						"tokens_used": 12960, "tokens_avail": 2048,
					},
					{
						"id": 12, "session_id": sid, "at": 1800003600.0, "trigger_reason": "manual",
						"pre_fingerprint": strings.Repeat("b", 64), "pre_message_count": 28,
						"dropped_ids": []int64{32, 33}, "dropped_count": 2,
						"kept_tail_from_id": 34, "summary_row_id": 55,
						"tokens_used": 9000, "tokens_avail": 2048,
					},
				},
			})
		case cslogSIDEmpty:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"session_id": sid, "count": 0, "items": []any{},
			})
		default:
			http.Error(w, `{"error":"no such session"}`, http.StatusNotFound)
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	t.Setenv("ZERG_PORT", strconv.Itoa(port))
}

// cslogRun —— 按命令行同一组旗标直调 `cmdChatCompactLog`。
func cslogRun(t *testing.T, sid string, fields []string) (int, string, string) {
	t.Helper()
	inv := &invocation{path: []string{"chat", "compact-log"}, kv: map[string][]string{}}
	inv.args = []string{sid}
	if len(fields) > 0 {
		inv.jsonGiven = true
		inv.fields = fields
	}
	var out, errOut bytes.Buffer
	rc := cmdChatCompactLog(inv, &out, &errOut)
	return rc, out.String(), errOut.String()
}

type cslogEnvelope struct {
	Items []map[string]any `json:"items"`
	Meta  struct {
		Count int `json:"count"`
	} `json:"meta"`
}

func cslogDecode(t *testing.T, stdout string) cslogEnvelope {
	t.Helper()
	var env cslogEnvelope
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &env); err != nil {
		t.Fatalf("输出不是合法 JSON：%v\n原文：%q", err, stdout)
	}
	return env
}

// TestChatCompactLogThreeStates — ③ 三态退码（本文件的主用例）。
func TestChatCompactLogThreeStates(t *testing.T) {
	cslogStub(t)

	// ── ① 有快照 ─────────────────────────────────────────────────────────
	rc, out, errOut := cslogRun(t, cslogSIDHas, []string{
		"compact_id", "at", "pre_fingerprint", "dropped_ids", "kept_tail_from_id", "summary_row_id", "tokens_used", "tokens_avail",
	})
	if rc != 0 {
		t.Fatalf("有快照应 rc=0，实得 %d；stderr=%q", rc, errOut)
	}
	env := cslogDecode(t, out)
	if env.Meta.Count != 2 || len(env.Items) != 2 {
		t.Fatalf("应有 2 行（meta.count=%d · items=%d）", env.Meta.Count, len(env.Items))
	}
	// 时间序：11 在 12 前（CLI 不得重排）
	if got := env.Items[0]["compact_id"]; got != "11" {
		t.Errorf("首行 compact_id = %v，应为 11（按时间序）", got)
	}
	if got := env.Items[1]["compact_id"]; got != "12" {
		t.Errorf("次行 compact_id = %v，应为 12", got)
	}
	first := env.Items[0]
	for _, kv := range []struct{ key, want string }{
		{"pre_fingerprint", strings.Repeat("a", 64)},
		{"dropped_ids", "4,5,6"}, // 逗号串（不是 `cell()` 的 `;`）—— 可直接贴回 SQL 的 IN (…)
		{"kept_tail_from_id", "7"},
		{"summary_row_id", "31"},
		{"tokens_used", "12960"},
		{"tokens_avail", "2048"},
	} {
		if got := first[kv.key]; got != kv.want {
			t.Errorf("%s = %v，应为 %q", kv.key, got, kv.want)
		}
	}

	// ── ② 会话在、0 行 ───────────────────────────────────────────────────
	// 机器面：空表 + count 0（「没压过」与「读不到」在机器面上必须可分，读不到是 rc=8）
	rc, out, errOut = cslogRun(t, cslogSIDEmpty, []string{"compact_id"})
	if rc != 0 {
		t.Fatalf("0 行应 rc=0（「没压过」不是错误），实得 %d；stderr=%q", rc, errOut)
	}
	env = cslogDecode(t, out)
	if env.Meta.Count != 0 || len(env.Items) != 0 {
		t.Fatalf("0 行应出空表（meta.count=%d · items=%d）", env.Meta.Count, len(env.Items))
	}
	// 人面：同一状态要多一句人话（否则用户分不清「没压过」和「命令没干活」）
	rc, out, errOut = cslogRun(t, cslogSIDEmpty, nil)
	if rc != 0 {
		t.Fatalf("人面 0 行应 rc=0，实得 %d；stderr=%q", rc, errOut)
	}
	if !strings.Contains(errOut, "还没有压缩边界快照") {
		t.Errorf("0 行应有一句提示，stderr=%q", errOut)
	}
	if strings.Contains(out, "trigger") {
		t.Errorf("0 行不应出数据行（只留表头或全空），stdout=%q", out)
	}

	// ── ③ 会话不存在 ─────────────────────────────────────────────────────
	rc, out, _ = cslogRun(t, cslogSIDGone, nil)
	if rc != 8 {
		t.Fatalf("会话不存在应 rc=8（not_found 档），实得 %d；stdout=%q", rc, out)
	}
	if strings.TrimSpace(out) != "" {
		t.Errorf("会话不存在时 stdout 应为空，实得 %q", out)
	}
}

// TestChatCompactLogTableFace — 人面：9 列、指纹截断、指针列原样（只钉「能看」，不重复 JSON 断言）。
func TestChatCompactLogTableFace(t *testing.T) {
	cslogStub(t)
	rc, out, errOut := cslogRun(t, cslogSIDHas, nil)
	if rc != 0 {
		t.Fatalf("rc=%d；stderr=%q", rc, errOut)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) < 3 {
		t.Fatalf("人面应 ≥3 行（表头 + 2 行），实得 %d：%q", len(lines), out)
	}
	head := strings.Split(lines[0], "\t")
	want := []string{"at", "snapshot", "trigger", "dropped", "tail_from", "summary_row", "used", "avail", "fingerprint"}
	if len(head) != len(want) {
		t.Fatalf("表头列数 = %d，应为 %d：%q", len(head), len(want), lines[0])
	}
	for i := range want {
		if head[i] != want[i] {
			t.Errorf("第 %d 列表头 = %q，应为 %q", i+1, head[i], want[i])
		}
	}
	// 指纹列必须**截短**（64 位全量在 JSON 面；人面留前 16 位 + 省略号）
	cols := strings.Split(lines[1], "\t")
	if !strings.HasPrefix(cols[len(cols)-1], strings.Repeat("a", 16)) || !strings.Contains(cols[len(cols)-1], "…") {
		t.Errorf("指纹列应为前 16 位 + 省略号，实得 %q", cols[len(cols)-1])
	}
	if got := cols[3]; got != "3" {
		t.Errorf("dropped 列 = %q，应为 3", got)
	}
}

// TestChatCompactInventoryMode — `chat compact-log inventory` 第二模（压缩·07）。
//
// 钉三条：① 位置参数 `inventory` **不是**会话 id（否则会走 404）；② 四类按固定顺序出表
// （token/home/internal_ip/email，零命中也占一行 —— 表是「逐类读数」不是「命中的那几类」）；
// ③ 人面有一行合计，机器面 meta 带 scanned/hit_rows/clean_rows/total。
func TestChatCompactInventoryMode(t *testing.T) {
	cslogStub(t)

	rc, out, errOut := cslogRun(t, "inventory", []string{"kind", "count"})
	if rc != 0 {
		t.Fatalf("盘点应 rc=0，实得 %d；stderr=%q", rc, errOut)
	}
	var env struct {
		Items []map[string]any `json:"items"`
		Meta  map[string]any   `json:"meta"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &env); err != nil {
		t.Fatalf("输出不是合法 JSON：%v\n原文：%q", err, out)
	}
	if len(env.Items) != 4 {
		t.Fatalf("应逐类 4 行，实得 %d：%q", len(env.Items), out)
	}
	wantKinds := []string{"token", "home", "internal_ip", "email"}
	wantCounts := []string{"1", "1", "0", "1"}
	for i, k := range wantKinds {
		if got := env.Items[i]["kind"]; got != k {
			t.Errorf("第 %d 行 kind=%v，应为 %s（顺序必须固定）", i, got, k)
		}
		if got := env.Items[i]["count"]; got != wantCounts[i] {
			t.Errorf("%s count=%v，应为 %s", k, got, wantCounts[i])
		}
	}
	for _, k := range []string{"scanned", "hit_rows", "clean_rows", "total"} {
		if _, ok := env.Meta[k]; !ok {
			t.Errorf("meta 缺 %s：%v", k, env.Meta)
		}
	}

	// 人面：一行抬头 + 四类表 + 合计
	rc, out, errOut = cslogRun(t, "inventory", nil)
	if rc != 0 {
		t.Fatalf("人面应 rc=0，实得 %d；stderr=%q", rc, errOut)
	}
	for _, want := range []string{"摘要脱敏盘点", "internal_ip", "合计 3 处"} {
		if !strings.Contains(out, want) {
			t.Errorf("人面缺 %q：%q", want, out)
		}
	}
}
