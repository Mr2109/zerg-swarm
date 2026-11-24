package api

// gap_pools_paging_test.go —— 意见池后端分页 + 固定字段（2026-11-24）。
//
// 覆盖「UI 意见池 300+ 条只看到几十条」：
//   - TestGapPoolsPagingTotal     —— 第一页 limit=50 回 50 条且 total=300
//   - TestGapPoolsPagingLastPage  —— offset=250, limit=50 ⇒ 回 50 条（末页可达）
//   - TestGapPoolsFixedFields     —— 每条都含 cid/status/body/when 四键
//   - TestGapPoolsOffsetBeyondTotal —— offset=9999 ⇒ 200 + 空 lines + total 正确
//
// 写盘一律 t.TempDir()——绝不碰 ~/.zerg。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// writeFakePool 往指定池件写 N 条假数据（每条 CID/STATUS 不同，便于断言）。返回写入路径。
func writeFakePool(t *testing.T, file string, n int) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	path := filepath.Join(dir, file)
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("创建假池件失败: %v", err)
	}
	defer f.Close()
	for i := 0; i < n; i++ {
		line := fmt.Sprintf(`{"cid":"CAND-0001-%04d","source":"human","status":"pending","raw":"symptom-%d","created_at":"2026-11-24T00:00:00Z"}`, i, i)
		if _, err := f.WriteString(line + "\n"); err != nil {
			t.Fatalf("写假池行失败: %v", err)
		}
	}
	return path
}

// doGapPoolReq 发一次 GET /api/gap-pools/<name>。
func doGapPoolReq(h *Handlers, name string, query string) *httptest.ResponseRecorder {
	path := "/api/gap-pools/" + name
	if query != "" {
		path += "?" + query
	}
	req := httptest.NewRequest(http.MethodGet, path, nil)
	w := httptest.NewRecorder()
	h.GapPoolHandler(w, req)
	return w
}

// gapPoolRespView 是接口响应的解析视图（字段名与 handler 一致）。
type gapPoolRespView struct {
	Pool    string          `json:"pool"`
	Total   int             `json:"total"`
	Missing bool            `json:"missing"`
	Path    string          `json:"path"`
	Offset  int             `json:"offset"`
	Limit   int             `json:"limit"`
	Lines   []gapPoolRecord `json:"lines"`
}

// TestGapPoolsPagingTotal —— 造 300 条假池，第一页 limit=50 ⇒ 回 50 条且 total=300。
func TestGapPoolsPagingTotal(t *testing.T) {
	_ = writeFakePool(t, "zerg-cli-gap-candidates.jsonl", 300)
	h := newTestHandlers()

	w := doGapPoolReq(h, "gap-candidates", "limit=50")
	if w.Code != http.StatusOK {
		t.Fatalf("状态码非 200: %d body=%s", w.Code, w.Body.String())
	}
	var resp gapPoolRespView
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应非合法 JSON: %v", err)
	}
	if resp.Total != 300 {
		t.Errorf("total = %d， want 300", resp.Total)
	}
	if resp.Offset != 0 {
		t.Errorf("offset = %d， want 0", resp.Offset)
	}
	if resp.Limit != 50 {
		t.Errorf("limit = %d， want 50", resp.Limit)
	}
	if len(resp.Lines) != 50 {
		t.Errorf("lines 条数 = %d， want 50", len(resp.Lines))
	}
	// 第一条 cid 应为 CAND-0001-0000（按落池序）。
	if resp.Lines[0].CID != "CAND-0001-0000" {
		t.Errorf("lines[0].CID = %q， want CAND-0001-0000", resp.Lines[0].CID)
	}
}

// TestGapPoolsPagingLastPage —— offset=250, limit=50 ⇒ 回 50 条（末页可达）。
func TestGapPoolsPagingLastPage(t *testing.T) {
	_ = writeFakePool(t, "zerg-cli-gap-candidates.jsonl", 300)
	h := newTestHandlers()

	w := doGapPoolReq(h, "gap-candidates", "offset=250&limit=50")
	if w.Code != http.StatusOK {
		t.Fatalf("状态码非 200: %d body=%s", w.Code, w.Body.String())
	}
	var resp gapPoolRespView
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应非合法 JSON: %v", err)
	}
	if resp.Total != 300 {
		t.Errorf("total = %d， want 300", resp.Total)
	}
	if resp.Offset != 250 {
		t.Errorf("offset = %d， want 250", resp.Offset)
	}
	if resp.Limit != 50 {
		t.Errorf("limit = %d， want 50", resp.Limit)
	}
	if len(resp.Lines) != 50 {
		t.Errorf("lines 条数 = %d， want 50", len(resp.Lines))
	}
	// 第一条 cid 应为 CAND-0001-0250。
	if resp.Lines[0].CID != "CAND-0001-0250" {
		t.Errorf("lines[0].CID = %q， want CAND-0001-0250", resp.Lines[0].CID)
	}
}

// TestGapPoolsFixedFields —— 每条记录都含 cid/status/body/when 四键。
func TestGapPoolsFixedFields(t *testing.T) {
	_ = writeFakePool(t, "zerg-cli-gap-candidates.jsonl", 300)
	h := newTestHandlers()

	w := doGapPoolReq(h, "gap-candidates", "offset=100&limit=10")
	if w.Code != http.StatusOK {
		t.Fatalf("状态码非 200: %d body=%s", w.Code, w.Body.String())
	}
	var resp gapPoolRespView
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应非合法 JSON: %v", err)
	}
	if len(resp.Lines) != 10 {
		t.Fatalf("lines 条数 = %d， want 10", len(resp.Lines))
	}
	for i, rec := range resp.Lines {
		if rec.CID == "" {
			t.Errorf("lines[%d].CID 空", i)
		}
		if rec.Status == "" {
			t.Errorf("lines[%d].Status 空", i)
		}
		if rec.Body == "" {
			t.Errorf("lines[%d].Body 空", i)
		}
		if rec.When == "" {
			t.Errorf("lines[%d].When 空", i)
		}
	}
}

// TestGapPoolsOffsetBeyondTotal —— offset=9999（越界）⇒ 200 + 空 lines + total 正确（不报 500）。
func TestGapPoolsOffsetBeyondTotal(t *testing.T) {
	_ = writeFakePool(t, "zerg-cli-gap-candidates.jsonl", 300)
	h := newTestHandlers()

	w := doGapPoolReq(h, "gap-candidates", "offset=9999")
	if w.Code != http.StatusOK {
		t.Fatalf("越界 offset 不应 500: 状态码 %d body=%s", w.Code, w.Body.String())
	}
	var resp gapPoolRespView
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应非合法 JSON: %v", err)
	}
	if resp.Total != 300 {
		t.Errorf("total = %d， want 300", resp.Total)
	}
	if resp.Offset != 9999 {
		t.Errorf("offset = %d， want 9999", resp.Offset)
	}
	if resp.Limit != 200 {
		t.Errorf("limit = %d， want 200（缺省）", resp.Limit)
	}
	if resp.Lines == nil || len(resp.Lines) != 0 {
		t.Errorf("lines 应为空，got %d 条", len(resp.Lines))
	}
}

// TestGapPoolsLimitCapped —— limit 超过 1000 被硬顶到 1000。
func TestGapPoolsLimitCapped(t *testing.T) {
	_ = writeFakePool(t, "zerg-cli-gap-candidates.jsonl", 300)
	h := newTestHandlers()

	w := doGapPoolReq(h, "gap-candidates", "limit=99999")
	if w.Code != http.StatusOK {
		t.Fatalf("状态码非 200: %d body=%s", w.Code, w.Body.String())
	}
	var resp gapPoolRespView
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应非合法 JSON: %v", err)
	}
	if resp.Limit != 1000 {
		t.Errorf("limit = %d， want 1000（硬顶）", resp.Limit)
	}
	if resp.Total != 300 {
		t.Errorf("total = %d， want 300", resp.Total)
	}
	// limit 硬顶 1000，但池内只有 300 条 ⇒ 返回全部 300 条。
	if len(resp.Lines) != 300 {
		t.Errorf("lines 条数 = %d， want 300", len(resp.Lines))
	}
}
