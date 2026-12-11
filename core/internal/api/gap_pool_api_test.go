package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
	"github.com/Mr2109/zerg-swarm/core/internal/store"
	"github.com/go-chi/chi/v5"
)

// writeGapPoolFile 在测试隔离的状态目录（TestMain 已把 ZERG_STATE_DIR 切到 t.TempDir()）
// 下写一个缺口池件；返回该池件名（statepath.File 下相对名）。
func writeGapPoolFile(t *testing.T, name string, lines []string) string {
	t.Helper()
	p := statepath.File(name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("建状态目录失败: %v", err)
	}
	var sb strings.Builder
	for _, l := range lines {
		sb.WriteString(l)
		sb.WriteString("\n")
	}
	if err := os.WriteFile(p, []byte(sb.String()), 0o644); err != nil {
		t.Fatalf("写池件 %s 失败: %v", name, err)
	}
	return name
}

// gapPoolFixture 装配真 Handlers（只读缺口面不依赖其它注入）+ chi 路由。
func gapPoolFixture(t *testing.T) http.Handler {
	t.Helper()
	h := &Handlers{
		Config:          &config.FleetConfig{Fleet: map[string]config.FleetNode{}},
		Store:           store.NewStore(),
		HeartbeatLogger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	r := chi.NewRouter()
	r.Get("/api/gap-pools", h.gapPoolHandler)
	r.Get("/api/gap-pools/*", h.gapPoolHandler)
	return r
}

func doGapPool(t *testing.T, h http.Handler, method, path, body string) (int, map[string]interface{}) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = bytes.NewBufferString(body)
	}
	req := httptest.NewRequest(method, path, rd)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	out := map[string]interface{}{}
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s %s 回体不是 JSON: %v（原文 %q）", method, path, err, w.Body.String())
		}
	}
	return w.Code, out
}

// TestGapPoolHandlerMissingFile — 池件不存在：total=0、missing=true、path 如实给出、lines 空。
func TestGapPoolHandlerMissingFile(t *testing.T) {
	h := gapPoolFixture(t)

	// 2026-11-21：状态目录是**包级**临时目录（TestMain 设），同包别的用例可能已写过这个池件 ⇒
	// 本用例要的是「件不存在」这一态，先把它删掉（临时目录，不影响真数据）。
	if err := os.Remove(statepath.File("zerg-cli-gap-candidates.jsonl")); err != nil && !os.IsNotExist(err) {
		t.Fatalf("清池件失败: %v", err)
	}
	// gap-candidates 池件未被 setUp 创建 ⇒ 走 missing 分支。
	code, body := doGapPool(t, h, http.MethodGet, "/api/gap-pools/gap-candidates", "")
	if code != http.StatusOK {
		t.Fatalf("缺池件应 200，实际 %d", code)
	}
	if got := body["total"].(float64); got != 0 {
		t.Fatalf("total 应为 0，实际 %v", got)
	}
	if got := body["missing"].(bool); got != true {
		t.Fatalf("missing 应为 true，实际 %v", got)
	}
	path := body["path"].(string)
	if path == "" || !strings.Contains(path, "zerg-cli-gap-candidates.jsonl") {
		t.Fatalf("path 应指向缺件，实际 %q", path)
	}
	lines, _ := body["lines"].([]interface{})
	if len(lines) != 0 {
		t.Fatalf("缺池件 lines 应空，实际 %d 行", len(lines))
	}
}

// TestGapPoolHandlerPaging — 池件 100 行：默认窗口 [0,200) 全回；offset/limit 可切片；越界回空。
// ★ 2026-11-24（任务「UI 意见池显示不全」）：原口径「尾 20 行」已废 —— 改为 offset/limit 分页 +
//
//	每条固定四字段（cid/status/body/when）。
func TestGapPoolHandlerPaging(t *testing.T) {
	lines := make([]string, 100)
	for i := range lines {
		lines[i] = `{"cid":"c-` + gapItoa(i) + `","status":"pending","symptom":"第 ` + gapItoa(i) + ` 条","created_at":"2026-11-24"}`
	}
	writeGapPoolFile(t, "zerg-cli-gap-candidates.jsonl", lines)
	h := gapPoolFixture(t)

	// ① 默认：offset=0 limit=200 ⇒ 100 条全回，四字段齐。
	code, body := doGapPool(t, h, http.MethodGet, "/api/gap-pools/gap-candidates", "")
	if code != http.StatusOK {
		t.Fatalf("有池件应 200，实际 %d", code)
	}
	if got := body["total"].(float64); got != 100 {
		t.Fatalf("total 应为 100，实际 %v", got)
	}
	if got := body["limit"].(float64); got != 200 {
		t.Fatalf("缺省 limit 应为 200，实际 %v", got)
	}
	gotLines, _ := body["lines"].([]interface{})
	if len(gotLines) != 100 {
		t.Fatalf("默认窗口应回 100 条（不再截尾 20），实际 %d", len(gotLines))
	}
	rec0, _ := gotLines[0].(map[string]interface{})
	for _, k := range []string{"cid", "status", "body", "when"} {
		if _, ok := rec0[k]; !ok {
			t.Fatalf("每条应含固定字段 %q，实得 %v", k, rec0)
		}
	}

	// ② 分页窗口：offset=90 limit=20 ⇒ 回 10 条，首条 c-90。
	code, body = doGapPool(t, h, http.MethodGet, "/api/gap-pools/gap-candidates?offset=90&limit=20", "")
	if code != http.StatusOK {
		t.Fatalf("分页应 200，实际 %d", code)
	}
	gotLines, _ = body["lines"].([]interface{})
	if len(gotLines) != 10 {
		t.Fatalf("offset=90 limit=20 应回 10 条，实际 %d", len(gotLines))
	}
	first, _ := gotLines[0].(map[string]interface{})
	if first["cid"] != "c-90" {
		t.Fatalf("窗口首条应 c-90，实际 %v", first["cid"])
	}

	// ③ 越界：offset=9999 ⇒ 200 + 空 lines + total 如实（不 500）。
	code, body = doGapPool(t, h, http.MethodGet, "/api/gap-pools/gap-candidates?offset=9999&limit=20", "")
	if code != http.StatusOK {
		t.Fatalf("越界 offset 应 200（不 500），实际 %d", code)
	}
	gotLines, _ = body["lines"].([]interface{})
	if len(gotLines) != 0 {
		t.Fatalf("越界 offset 应回空，实际 %d", len(gotLines))
	}
	if got := body["total"].(float64); got != 100 {
		t.Fatalf("越界时 total 仍应 100，实际 %v", got)
	}
}

func TestGapPoolHandlerLimitZero(t *testing.T) {
	lines := []string{"a", "b", "c"}
	writeGapPoolFile(t, "zerg-cli-gaps.jsonl", lines)

	h := gapPoolFixture(t)
	code, body := doGapPool(t, h, http.MethodGet, "/api/gap-pools/gaps?limit=0", "")
	if code != http.StatusOK {
		t.Fatalf("limit=0 应 200，实际 %d", code)
	}
	if got := body["total"].(float64); got != 3 {
		t.Fatalf("total 应为 3，实际 %v", got)
	}
	gotLines, _ := body["lines"].([]interface{})
	if len(gotLines) != 3 {
		t.Fatalf("limit=0 应全量 3 行，实际 %d", len(gotLines))
	}
}

// TestGapPoolHandlerUnknown — 未知池名 ⇒ 404 + POOL_UNKNOWN。
func TestGapPoolHandlerUnknown(t *testing.T) {
	h := gapPoolFixture(t)
	code, body := doGapPool(t, h, http.MethodGet, "/api/gap-pools/nope", "")
	if code != http.StatusNotFound {
		t.Fatalf("未知池名应 404，实际 %d", code)
	}
	if _, ok := body["error"]; !ok {
		t.Fatalf("未知池名应带 error 字段，实际 %v", body)
	}
}

// TestGapPoolHandlerListAll — 直接 GET /api/gap-pools 列出两个池概要。
func TestGapPoolHandlerListAll(t *testing.T) {
	writeGapPoolFile(t, "zerg-cli-gap-candidates.jsonl", []string{"x", "y"})
	writeGapPoolFile(t, "zerg-cli-gaps.jsonl", []string{"z"})

	h := gapPoolFixture(t)
	code, body := doGapPool(t, h, http.MethodGet, "/api/gap-pools", "")
	if code != http.StatusOK {
		t.Fatalf("池清单应 200，实际 %d", code)
	}
	pools, _ := body["pools"].([]interface{})
	if len(pools) != 2 {
		t.Fatalf("应列 2 个池，实际 %d", len(pools))
	}
}

// itoa — 极小 int→ascii（避免 import fmt 污染本用例，仅本文件用）。
func gapItoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}

// TestGapPoolHandlerEmptyFile —— 池件存在但空：total=0 / missing=false / lines 空。
// 与缺件分支的区别只在 missing 一格（空件是「有池子、没内容」，不是「没池子」）。
func TestGapPoolHandlerEmptyFile(t *testing.T) {
	writeGapPoolFile(t, "zerg-cli-gap-candidates.jsonl", nil) // 空件
	h := gapPoolFixture(t)

	code, body := doGapPool(t, h, http.MethodGet, "/api/gap-pools/gap-candidates", "")
	if code != http.StatusOK {
		t.Fatalf("空池件应 200，实际 %d", code)
	}
	if got := body["total"].(float64); got != 0 {
		t.Fatalf("total 应为 0，实际 %v", got)
	}
	if got := body["missing"].(bool); got != false {
		t.Fatalf("空件 missing 应为 false（池子在、只是没内容），实际 %v", got)
	}
	lines, _ := body["lines"].([]interface{})
	if len(lines) != 0 {
		t.Fatalf("空件 lines 应空，实际 %d 行", len(lines))
	}
}
