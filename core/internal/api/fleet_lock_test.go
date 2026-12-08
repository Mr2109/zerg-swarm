package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/modellock"
	"github.com/Mr2109/zerg-swarm/core/internal/store"
)

func newLockTestHandlers(t *testing.T) (*Handlers, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "model_locks.json")
	t.Setenv("ZERG_MODEL_LOCKS", p)
	h := &Handlers{Config: &config.FleetConfig{
		Fleet: map[string]config.FleetNode{"Mr2109": {Host: "127.0.0.1", Port: 9400}},
		Models: map[string][]config.ModelCandidate{
			"qwen4-35b": {{Host: "Mr2109", File: "/tmp/qwen4.gguf", MemGb: 30}},
		},
	}}
	return h, p
}

func doLock(t *testing.T, h *Handlers, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/fleet/lock", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.FleetLockHandler(rec, req)
	return rec
}

func TestFleetLockRoundTrip(t *testing.T) {
	h, p := newLockTestHandlers(t)
	if rec := doLock(t, h, `{"machine":"Mr2109","model":"qwen4-35b","locked":true}`); rec.Code != 200 {
		t.Fatalf("锁定应 200，得到 %d：%s", rec.Code, rec.Body.String())
	}
	tab, err := modellock.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if m, _, ok := modellock.Lookup(tab, "Mr2109"); !ok || m != "qwen4-35b" {
		t.Fatalf("落盘锁 = %q,%v", m, ok)
	}

	// 解锁（同端点，幂等）
	if rec := doLock(t, h, `{"machine":"Mr2109","locked":false}`); rec.Code != 200 {
		t.Fatalf("解锁应 200，得到 %d", rec.Code)
	}
	tab, _ = modellock.Load(p)
	if _, _, ok := modellock.Lookup(tab, "Mr2109"); ok {
		t.Fatal("解锁后不应再命中")
	}
	if len(tab.Locks) != 0 {
		t.Fatalf("解锁后应无行，得到 %d", len(tab.Locks))
	}
}

// TestFleetLockIslandMarker 钉住判据16「孤岛上限」的可机检面：
// 锁定后仅剩 1 台可跑 ⇒ 响应必须带 island=true（布尔读数）+ runnable_machines=1，
// 且仍 200 不拒（是否拒由人拍，本轮只做「可见」）。
func TestFleetLockIslandMarker(t *testing.T) {
	h, _ := newLockTestHandlers(t) // 名册里 qwen4-35b 只有 Mr2109 一台候选
	rec := doLock(t, h, `{"machine":"Mr2109","model":"qwen4-35b","locked":true}`)
	if rec.Code != 200 {
		t.Fatalf("孤岛锁定仍应 200（只标不拒），得到 %d：%s", rec.Code, rec.Body.String())
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应非 JSON：%v", err)
	}
	if v, ok := resp["island"].(bool); !ok || !v {
		t.Fatalf("应带机检键 island=true，实得 %#v", resp["island"])
	}
	if n, ok := resp["runnable_machines"].(float64); !ok || n != 1 {
		t.Fatalf("runnable_machines 应为 1，实得 %#v", resp["runnable_machines"])
	}
	if w, ok := resp["warn"].(string); !ok || w == "" {
		t.Fatalf("warn 人读面不应丢，实得 %#v", resp["warn"])
	}
}

func TestFleetLockModelNotDeployed(t *testing.T) {
	h, p := newLockTestHandlers(t)
	rec := doLock(t, h, `{"machine":"Mr2109","model":"qwen38-strata-iq2xs","locked":true}`)
	if rec.Code != 404 {
		t.Fatalf("未部署模型应 404，得到 %d", rec.Code)
	}
	if _, err := os.Stat(p); err == nil {
		// 允许文件存在（空表），但不能有锁行
		tab, _ := modellock.Load(p)
		if len(tab.Locks) != 0 {
			t.Fatal("拒绝时不得写入锁行")
		}
	}
}

func TestFleetLockBadTableRefusesWrite(t *testing.T) {
	h, p := newLockTestHandlers(t)
	if err := os.WriteFile(p, []byte("{not-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := doLock(t, h, `{"machine":"Mr2109","model":"qwen4-35b","locked":true}`)
	if rec.Code != 409 {
		t.Fatalf("坏表应 409 拒写，得到 %d", rec.Code)
	}
	raw, _ := os.ReadFile(p)
	if string(raw) != "{not-json" {
		t.Fatal("拒写时不得改动坏件")
	}
}

func TestFleetLockProjection(t *testing.T) {
	h, _ := newLockTestHandlers(t)
	if rec := doLock(t, h, `{"machine":"Mr2109","model":"qwen4-35b","locked":true}`); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	out := h.projectStatusMachines(map[string]*store.FleetSnapshot{"Mr2109": {Machine: "Mr2109"}})
	if out["Mr2109"] == nil || out["Mr2109"].LockedModel != "qwen4-35b" {
		t.Fatalf("投影应带 locked_model，得到 %+v", out["Mr2109"])
	}
}

func TestFleetLocksList(t *testing.T) {
	h, _ := newLockTestHandlers(t)
	doLock(t, h, `{"machine":"Mr2109","model":"qwen4-35b","locked":true}`)
	req := httptest.NewRequest(http.MethodGet, "/api/fleet/locks", nil)
	rec := httptest.NewRecorder()
	h.FleetLocksHandler(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "qwen4-35b") {
		t.Fatalf("列表应含锁行：%d %s", rec.Code, rec.Body.String())
	}
}
