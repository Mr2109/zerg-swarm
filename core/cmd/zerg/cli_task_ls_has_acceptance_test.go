// cli_task_ls_has_acceptance_test.go —— `task ls --json has_acceptance` 三格牙（任务 task-1793900286085661000 第②条）。
//
// 病（改前现读）：`zerg task ls --json acceptance` ⇒ rc=2「未知字段 "acceptance"」；合法字段表里
// 既无 `acceptance` 也无任何「有/无验收」列 ⇒ 列表面根本看不出哪条任务带验收（只能逐条 `task show`）。
//
// 判据三格（每格一枚牙）：
//
//	① 有验收 ⇒ `has_acceptance` = 裸布尔 `true`（不是 "true" 字符串、不是 null）；
//	② 无验收（缺键 / null / 空数组）⇒ 裸布尔 `false`（键恒在 · ✗ null · ✗ 空串）；
//	③ 拼错字段名 ⇒ rc=2，判词点名坏名，合法字段表里**含** `has_acceptance`。
//
// 另加一枚负控：人面（非 `--json`）表头**不长出**这一列（列表面宽度口径不许被动）。
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// haTaskLsFixture —— 四条：①数组非空 ②缺键 ③空数组 ④null。字符串形态另由 ⑤ 覆盖。
const haTaskLsFixture = `{"tasks":[` +
	`{"id":"task-acc-1","status":"queued","model":"m1","machine":"Mr2109","priority":"P10","description":"有验收","acceptance":["判据甲","判据乙"]},` +
	`{"id":"task-acc-2","status":"queued","model":"m1","machine":"Mr2109","priority":"P10","description":"缺键"},` +
	`{"id":"task-acc-3","status":"done","model":"m2","machine":"edge-node","priority":"P20","description":"空数组","acceptance":[]},` +
	`{"id":"task-acc-4","status":"done","model":"m2","machine":"edge-node","priority":"P20","description":"null","acceptance":null},` +
	`{"id":"task-acc-5","status":"done","model":"m2","machine":"edge-node","priority":"P20","description":"字符串形态","acceptance":"一条判据"}]}`

// haTaskLsMaster 起一枚隔离主控（只认 `/api/tasks`）。
func haTaskLsMaster(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZERG_STATE_DIR", filepath.Join(home, ".zerg", "state"))
	mux := http.NewServeMux()
	mux.HandleFunc("/api/tasks", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, haTaskLsFixture)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	t.Setenv("ZERG_PORT", strings.TrimPrefix(srv.URL, "http://127.0.0.1:"))
}

// haTaskLsRun 跑一次 `task ls <extra…>`。
func haTaskLsRun(t *testing.T, extra ...string) (stdout, stderr string, rc int) {
	t.Helper()
	var out, errb strings.Builder
	rc = RunForTest(append([]string{"task", "ls"}, extra...), &out, &errb)
	return out.String(), errb.String(), rc
}

// haTaskLsCells 摊出 `items[].has_acceptance` 的**原生 JSON 形态**（保真：字符串 "true" 与布尔 true 可辨）。
func haTaskLsCells(t *testing.T, stdout string) map[string]json.RawMessage {
	t.Helper()
	var env struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("`--json` 不是合法包封：%v · stdout=%q", err, stdout)
	}
	out := make(map[string]json.RawMessage, len(env.Items))
	for _, it := range env.Items {
		var id string
		if err := json.Unmarshal(it["id"], &id); err != nil {
			t.Fatalf("items[].id 不是字符串：%v · %s", err, it["id"])
		}
		out[id] = it["has_acceptance"]
	}
	return out
}

// TestTaskLsHasAcceptance_TrueCellIsBareBool —— 判据①：有验收 ⇒ 裸布尔 true（非 "true" · 非 null）。
func TestTaskLsHasAcceptance_TrueCellIsBareBool(t *testing.T) {
	haTaskLsMaster(t)

	stdout, stderr, rc := haTaskLsRun(t, "--json", "id,has_acceptance")
	if rc != 0 {
		t.Fatalf("`--json has_acceptance` 退码应 0，实得 %d · stderr=%s", rc, stderr)
	}
	cells := haTaskLsCells(t, stdout)
	for _, id := range []string{"task-acc-1", "task-acc-5"} {
		got, ok := cells[id]
		if !ok {
			t.Fatalf("%s 缺 has_acceptance 键（键必须恒在）· stdout=%s", id, stdout)
		}
		if string(got) != "true" {
			t.Fatalf("%s 有验收 ⇒ 应裸布尔 true，实得 %q（✗ \"true\" 字符串 / ✗ null）", id, string(got))
		}
	}
	if len(cells) != 5 {
		t.Fatalf("应回 5 条，实得 %d · stdout=%s", len(cells), stdout)
	}
}

// TestTaskLsHasAcceptance_FalseCellNeverNull —— 判据②：缺键 / 空数组 / null ⇒ 裸布尔 false（✗ null ✗ 空串）。
func TestTaskLsHasAcceptance_FalseCellNeverNull(t *testing.T) {
	haTaskLsMaster(t)

	stdout, stderr, rc := haTaskLsRun(t, "--json", "id,has_acceptance")
	if rc != 0 {
		t.Fatalf("`--json has_acceptance` 退码应 0，实得 %d · stderr=%s", rc, stderr)
	}
	cells := haTaskLsCells(t, stdout)
	for _, id := range []string{"task-acc-2", "task-acc-3", "task-acc-4"} {
		got, ok := cells[id]
		if !ok {
			t.Fatalf("%s 缺 has_acceptance 键（无验收也必须出 false，✗ 略键）· stdout=%s", id, stdout)
		}
		if string(got) != "false" {
			t.Fatalf("%s 无验收 ⇒ 应裸布尔 false，实得 %q（✗ null / ✗ 空串）", id, string(got))
		}
	}
	if strings.Contains(stdout, `"has_acceptance":null`) || strings.Contains(stdout, `"has_acceptance":""`) {
		t.Fatalf("has_acceptance 出了 null / 空串（布尔列只许两态）· stdout=%s", stdout)
	}
}

// TestTaskLsHasAcceptance_TypoStillRc2NamedFields —— 判据③：拼错字段 ⇒ rc=2 且合法字段表含 has_acceptance。
func TestTaskLsHasAcceptance_TypoStillRc2NamedFields(t *testing.T) {
	haTaskLsMaster(t)

	stdout, stderr, rc := haTaskLsRun(t, "--json", "has_accepatance")
	if rc != exitUsage {
		t.Fatalf("拼错字段 ⇒ 退码应 %d，实得 %d · stdout=%q · stderr=%s", exitUsage, rc, stdout, stderr)
	}
	if strings.Contains(stdout, "task-acc-") {
		t.Fatalf("用法错 ⇒ 不许出任何数据行，实得 %q", stdout)
	}
	if !strings.Contains(stderr, `未知字段 "has_accepatance"`) {
		t.Fatalf("判词要点名坏字段，实得 %q", stderr)
	}
	if !strings.Contains(stderr, "合法字段:") || !strings.Contains(stderr, "has_acceptance") {
		t.Fatalf("合法字段表要点名 has_acceptance，实得 %q", stderr)
	}
}

// TestTaskLsHasAcceptance_HumanHeaderUnchanged —— 负控：人面表头不长出 has_acceptance（列宽口径不动）。
func TestTaskLsHasAcceptance_HumanHeaderUnchanged(t *testing.T) {
	haTaskLsMaster(t)

	stdout, stderr, rc := haTaskLsRun(t)
	if rc != 0 {
		t.Fatalf("人面 `task ls` 退码应 0，实得 %d · stderr=%s", rc, stderr)
	}
	first := strings.SplitN(stdout, "\n", 2)[0]
	if strings.Contains(first, "has_acceptance") {
		t.Fatalf("人面表头默认不许长出 has_acceptance，实得表头 %q", first)
	}
	if !strings.Contains(first, "artifact_present") {
		t.Fatalf("人面表头应保持原列集（含 artifact_present），实得 %q", first)
	}
}
