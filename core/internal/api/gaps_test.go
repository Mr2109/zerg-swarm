package api

// gaps_test.go —— `/api/gaps` 的判据（P3 · 2026-12-12）。
//
// 钉四件：① 默认只出「仍缺」 ② 排序 P0 → P1 → 其他 ③ 坏行计数但不出包 ④ 空账出空数组（✗ null）

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func writeGapLedger(t *testing.T, dir string, lines []string) {
	t.Helper()
	p := filepath.Join(dir, "zerg-cli-gaps.jsonl")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := ""
	for _, l := range lines {
		body += l + "\n"
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func callGaps(t *testing.T, query string) map[string]any {
	t.Helper()
	h := &Handlers{}
	req := httptest.NewRequest("GET", "/api/gaps"+query, nil)
	rec := httptest.NewRecorder()
	h.GapsHandler(rec, req)
	if rec.Code != 200 {
		t.Fatalf("状态码应 200，实得 %d：%s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("响应不是 JSON：%v", err)
	}
	return out
}

func TestGapsHandlerFilterSortAndBadLines(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	writeGapLedger(t, dir, []string{
		`{"id":"GAP-20260101-01","state":"仍缺","prio":"P2","symptom":"p2"}`,
		`{"id":"GAP-20260101-02","state":"仍缺","prio":"P0","symptom":"p0"}`,
		`{"id":"GAP-20260101-03","state":"已解","prio":"P0","symptom":"solved"}`,
		`{"id":"GAP-20260101-04","state":"仍缺","symptom":"no-prio"}`,
		`not a json line`,
	})

	out := callGaps(t, "")
	items, _ := out["items"].([]any)
	if len(items) != 3 {
		t.Fatalf("默认应只出 3 条仍缺，实得 %d", len(items))
	}
	first := items[0].(map[string]any)
	if first["id"] != "GAP-20260101-02" {
		t.Fatalf("P0 必须排第一，实得 %v", first["id"])
	}
	last := items[len(items)-1].(map[string]any)
	if last["id"] != "GAP-20260101-04" {
		t.Fatalf("无 prio 的必须排最后（✗ 当 P0），实得 %v", last["id"])
	}
	if bad, _ := out["bad_lines"].(float64); bad != 1 {
		t.Fatalf("坏行应计 1，实得 %v", out["bad_lines"])
	}

	// 点名 state=已解 ⇒ 只剩那一条
	out = callGaps(t, "?state=已解")
	items, _ = out["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != "GAP-20260101-03" {
		t.Fatalf("state=已解 过滤不对：%v", items)
	}
}

func TestGapsHandlerEmptyLedger(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	writeGapLedger(t, dir, nil)

	out := callGaps(t, "")
	if items, ok := out["items"].([]any); !ok || len(items) != 0 {
		t.Fatalf("空账应出空数组（✗ null），实得 %v", out["items"])
	}
}
