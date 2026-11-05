package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/store"
	"github.com/Mr2109/zerg-swarm/shared/protocol"
)

// TestProtocolGateNegatives —— 本单要求的**四条负控 + 一条放行正控**（走真实 HTTP 入口）。
//
// 四个负控：
//
//	① 缺 schema		    ⇒ 400 · PROTOCOL_INCOMPATIBLE · protocol_missing · rc=2
//	② 主版本高（v2）	    ⇒ 400 · protocol_too_new（提示升级本端）
//	③ 主版本低（v0）	    ⇒ 400 · protocol_too_old（提示升级对端）
//	④ 同版本但**缺字段** ⇒ **放行**（不得只因缺字段就拒 —— 本单硬约束）
func TestProtocolGateNegatives(t *testing.T) {
	// 闸后面挂一个探针：放行时看到原样体（证明闸没吃掉/改写字节）。
	passed := ""
	probe := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := readProtocolEnvelope(w, r, "test")
		if !ok {
			return
		}
		passed = string(body)
		w.WriteHeader(http.StatusNoContent)
	})

	cases := []struct {
		name       string
		body       string
		wantStatus int
		wantReason string
	}{
		{"正控-完整信封", `{"schema":"zerg/v1","machine":"edge-node","healthy":true}`, 204, ""},
		{"负控①缺 schema", `{"machine":"edge-node","healthy":true}`, 400, "protocol_missing"},
		{"负控①空体", ``, 400, "protocol_missing"},
		{"负控②主版本高", `{"schema":"zerg/v2","machine":"edge-node"}`, 400, "protocol_too_new"},
		{"负控③主版本低", `{"schema":"zerg/v0","machine":"edge-node"}`, 400, "protocol_too_old"},
		{"负控④同版本缺字段（应放行）", `{"schema":"zerg/v1"}`, 204, ""},
		{"同版本多未知键（应放行）", `{"schema":"zerg/v1","x_new_field":1}`, 204, ""},
		{"形状坏", `{"schema":"1"}`, 400, "protocol_malformed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			passed = ""
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/fleet/heartbeat", strings.NewReader(c.body))
			probe.ServeHTTP(rec, req)
			if rec.Code != c.wantStatus {
				t.Fatalf("状态 = %d（要 %d）体=%s", rec.Code, c.wantStatus, rec.Body.String())
			}
			// 读数入日志（-v 可见）：交付要的是「真跑出来的拒执体」，不是断言通过四个字。
			if c.wantReason == "" {
				t.Logf("读数：HTTP %d · 放行体=%s", rec.Code, passed)
			} else {
				t.Logf("读数：HTTP %d · %s", rec.Code, strings.TrimSpace(rec.Body.String()))
			}
			if c.wantReason == "" {
				if passed != c.body {
					t.Fatalf("放行体被改写：%q（原 %q）", passed, c.body)
				}
				return
			}
			var got map[string]interface{}
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("拒执响应不是 JSON：%s", rec.Body.String())
			}
			if got["reason"] != c.wantReason {
				t.Fatalf("reason = %v（要 %s）", got["reason"], c.wantReason)
			}
			if got["rc"] != float64(protocol.RCode) {
				t.Fatalf("rc = %v（要 %d）", got["rc"], protocol.RCode)
			}
			if got["supported"] != protocol.Supported() {
				t.Fatalf("supported = %v（要 %s）", got["supported"], protocol.Supported())
			}
			errObj, _ := got["error"].(map[string]interface{})
			if errObj["type"] != "PROTOCOL_INCOMPATIBLE" {
				t.Fatalf("error.type = %v", errObj["type"])
			}
		})
	}
}

// TestHeartbeatRejectsAndAccepts —— 真 handler 上的两端：缺 schema 拒、同版本缺字段放行。
func TestHeartbeatRejectsAndAccepts(t *testing.T) {
	h := &Handlers{Store: store.NewStore(), HeartbeatLogger: slog.Default()}

	// 负控①：老客户端（不带 schema）⇒ 400，且**不许**落库（拒在入口，不是解完再拒）。
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/fleet/heartbeat",
		strings.NewReader(`{"machine":"edge-node","healthy":true}`))
	h.HeartbeatHandler(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "protocol_missing") {
		t.Fatalf("缺 schema 应 400/protocol_missing，实得 %d %s", rec.Code, rec.Body.String())
	}

	// 正控：同版本、只有 schema+machine（其余字段全缺）⇒ 必须 200（不得只因缺字段拒）。
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/fleet/heartbeat",
		strings.NewReader(`{"schema":"zerg/v1","machine":"edge-node"}`))
	h.HeartbeatHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("同版本缺字段应放行（200），实得 %d %s", rec.Code, rec.Body.String())
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("心跳响应不是 JSON：%s", rec.Body.String())
	}
}
