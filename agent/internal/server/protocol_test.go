package server

// protocol_test.go —— 子端侧的**协议版本协商**负控（信封带 schema；不兼容即拒）。
//
// 口径（与 shared/protocol 同一份，主控侧 core/internal/api/protocol_envelope_test.go 同组）：
//  ① 缺 schema		    ⇒ 400 · protocol_missing · rc=2（✗ 猜版本）
//  ② 主版本高（v2）	    ⇒ 400 · protocol_too_new（本端该升级）
//  ③ 主版本低（v0）	    ⇒ 400 · protocol_too_old（对端该升级）
//  ④ 同版本但**缺业务字段** ⇒ **放行**（落到业务校验；不得只因缺字段就拒 —— 本单硬约束）
//
// 另外钉住两件只增不改的事：写端点集合覆盖 /load /unload /pin /unpin /hatch（/infer 不在列）、
// 以及 writeJSON 出口盖章（响应信封也带协议号）。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// postPinRaw 直接打 handlePin（✗ 不做任何补键 —— 负控要的就是「对端发什么就是什么」）。
func postPinRaw(t *testing.T, s *Server, body string) (int, map[string]interface{}) {
	t.Helper()
	req := httptest.NewRequest("POST", "/pin", strings.NewReader(body))
	req.Header.Set("X-Auth-Token", "tok")
	rec := httptest.NewRecorder()
	s.handlePin(rec, req)
	var out map[string]interface{}
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("响应不是 JSON: %q (%v)", rec.Body.String(), err)
		}
	}
	return rec.Code, out
}

func errType(out map[string]interface{}) string {
	e, _ := out["error"].(map[string]interface{})
	t, _ := e["type"].(string)
	return t
}

func TestProtocolGate_RejectsIncompatibleEnvelopes(t *testing.T) {
	cases := []struct {
		name   string
		body   string
		reason string
	}{
		{"负控①缺 schema", `{"model":"m","ttl_s":60}`, "protocol_missing"},
		{"负控①空体", ``, "protocol_missing"},
		{"负控②主版本高", `{"schema":"zerg/v2","model":"m","ttl_s":60}`, "protocol_too_new"},
		{"负控③主版本低", `{"schema":"zerg/v0","model":"m","ttl_s":60}`, "protocol_too_old"},
		{"形状坏", `{"schema":"zerg1","model":"m","ttl_s":60}`, "protocol_malformed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := pinServer()
			code, out := postPinRaw(t, s, c.body)
			if code != http.StatusBadRequest {
				t.Fatalf("应 400，实得 %d（%+v）", code, out)
			}
			if errType(out) != "PROTOCOL_INCOMPATIBLE" {
				t.Fatalf("error.type 应为 PROTOCOL_INCOMPATIBLE，实得 %+v", out["error"])
			}
			if out["reason"] != c.reason {
				t.Fatalf("reason = %v（要 %s）", out["reason"], c.reason)
			}
			if out["rc"] != float64(2) {
				t.Fatalf("rc = %v（要 2）", out["rc"])
			}
		})
	}
}

// 负控④（放行）：同主版本、**业务字段全缺** ⇒ 不许被协议闸拒；真实错因是业务面的 missing_model。
func TestProtocolGate_SameVersionMissingFieldsPasses(t *testing.T) {
	s := pinServer()
	code, out := postPinRaw(t, s, `{"schema":"zerg/v1"}`)
	if code != http.StatusBadRequest {
		t.Fatalf("缺 model/ttl_s 应落到业务校验（400），实得 %d（%+v）", code, out)
	}
	if errType(out) == "PROTOCOL_INCOMPATIBLE" {
		t.Fatalf("✗ 不得只因缺字段就拒（那是业务校验的活）：%+v", out)
	}
	if out["error"] != "missing_model" {
		t.Fatalf("应报 missing_model，实得 %+v", out["error"])
	}
}

// 写端点覆盖：控制面五个写端点都过闸；/infer（OpenAI 透传）不在闸内，一个字节都不动。
func TestProtocolGate_PathCoverage(t *testing.T) {
	s := pinServer()
	for _, p := range []string{"/load", "/unload", "/pin", "/unpin", "/hatch"} {
		req := httptest.NewRequest("POST", p, strings.NewReader(`{"model":"m"}`))
		rec := httptest.NewRecorder()
		if s.checkProtocol(rec, req) {
			t.Fatalf("%s 缺 schema 应被拒（放行会绕过版本协商）", p)
		}
	}
	for _, p := range []string{"/infer", "/infer/reload", "/status", "/eggs"} {
		req := httptest.NewRequest("POST", p, strings.NewReader(`{"model":"m"}`))
		rec := httptest.NewRecorder()
		if !s.checkProtocol(rec, req) {
			t.Fatalf("%s 不应过信封闸（透传/只读面，塞 Zerg 信封会破坏三方协议）", p)
		}
	}
}

// 响应信封：writeJSON 出口统一盖章，且原键一个不丢（只加不改）。
func TestWriteJSON_StampsSchema(t *testing.T) {
	rec := httptest.NewRecorder()
	writeJSON(rec, http.StatusOK, map[string]interface{}{"ok": true, "model": "m"})
	var out map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("响应不是 JSON：%q", rec.Body.String())
	}
	if out["schema"] != "zerg/v1" {
		t.Fatalf("响应信封缺协议号：%q", rec.Body.String())
	}
	if out["ok"] != true || out["model"] != "m" {
		t.Fatalf("原有键丢了：%q", rec.Body.String())
	}
}
