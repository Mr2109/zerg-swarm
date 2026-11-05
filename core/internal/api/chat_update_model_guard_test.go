package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

// 本文件钉的是 UpdateModel 的三个口子（2026-11-04）：
//
//	① 模型名零校验       ⇒ 假名必须 400，且点名最近似的合法名
//	② decode 错误被丢弃  ⇒ 坏 JSON 必须 400，且**不得落库**
//	③ 不看 RowsAffected  ⇒ 会话不存在必须 404（不是 200 {"ok":true}）

const (
	updateModelSeed   = "gemma-4-12B"    // 会话初始模型（必须在路由表里）
	updateModelTarget = "example-35b-v2" // 合法切换目标（必须在路由表里）
)

// newUpdateModelFixture — 临时对话库 + 一条会话 + 与生产同形的 chi 路由。
func newUpdateModelFixture(t *testing.T) (*ChatHandlers, *chat.ChatStore, string, http.Handler) {
	t.Helper()
	t.Setenv("ZERG_CHAT_DB_PATH", filepath.Join(t.TempDir(), "chat.db"))
	store, err := chat.OpenChatStore()
	if err != nil {
		t.Fatalf("打开对话库失败：%v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	// 夹具前置：这两个名字必须真在权威集合里，否则后面「合法名 200」会因夹具而红，
	// 读起来像是实现坏了。
	_, set, source := chatAuthoritativeModels()
	for _, n := range []string{updateModelSeed, updateModelTarget} {
		if _, ok := set[n]; !ok {
			t.Fatalf("夹具不成立：%q 不在权威集合（%s）⇒ 先把测试常量换成路由表里真有的名字", n, source)
		}
	}

	se, err := store.CreateSession(updateModelSeed, "test", "", "")
	if err != nil {
		t.Fatalf("建会话失败：%v", err)
	}
	h := NewChatHandlers(store, nil)
	r := chi.NewRouter()
	r.Post("/api/chat/sessions/{id}/model", h.UpdateModel)
	return h, store, se.ID, r
}

func doUpdateModel(t *testing.T, h http.Handler, id, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/chat/sessions/"+id+"/model", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeUpdateModelBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("响应不是 JSON（status=%d body=%q）：%v", rec.Code, rec.Body.String(), err)
	}
	return out
}

func mustSessionModel(t *testing.T, store *chat.ChatStore, id string) string {
	t.Helper()
	se, err := store.GetSession(id)
	if err != nil {
		t.Fatalf("读会话失败（id=%s）：%v", id, err)
	}
	return se.Model
}

// ① 合法名 ⇒ 200，且库里读回同一个名字（不只看响应体）。
func TestUpdateModelAcceptsKnownModel(t *testing.T) {
	_, store, sid, h := newUpdateModelFixture(t)

	rec := doUpdateModel(t, h, sid, `{"model":"`+updateModelTarget+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("合法名应 200，实得 %d（body=%q）", rec.Code, rec.Body.String())
	}
	body := decodeUpdateModelBody(t, rec)
	if body["ok"] != true {
		t.Fatalf("合法名响应缺 ok:true：%#v", body)
	}
	if got, _ := body["model"].(string); got != updateModelTarget {
		t.Fatalf("响应回显 model=%q，期望 %q", got, updateModelTarget)
	}
	if got := mustSessionModel(t, store, sid); got != updateModelTarget {
		t.Fatalf("落库 model=%q，期望 %q（200 但没写进去＝假成功）", got, updateModelTarget)
	}
}

// ② 假名 ⇒ 400 + 建议合法名，且库里的模型**一字不动**。
//
// 变异（必红）：把 handler 里的 `chatModelAllowed` 判断删掉 ⇒ 第一个子用例变成 200。
func TestUpdateModelRejectsUnknownModelWithSuggestion(t *testing.T) {
	t.Run("错一个字符", func(t *testing.T) {
		_, store, sid, h := newUpdateModelFixture(t)
		bogus := updateModelTarget + "b" // example-35b-v2b

		rec := doUpdateModel(t, h, sid, `{"model":"`+bogus+`"}`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("假名应 400，实得 %d（body=%q）", rec.Code, rec.Body.String())
		}
		body := decodeUpdateModelBody(t, rec)
		sug, _ := body["suggestion"].(string)
		if sug != updateModelTarget {
			t.Fatalf("建议名=%q，期望 %q（400 必须点名最近似的合法名，不能只说“无效”）", sug, updateModelTarget)
		}
		msg, _ := body["error"].(string)
		if !strings.Contains(msg, updateModelTarget) || !strings.Contains(msg, bogus) {
			t.Fatalf("错误文案没同时点名假名与建议名：%q", msg)
		}
		if n, ok := body["known_models"].(float64); !ok || n < 2 {
			t.Fatalf("known_models 读数不对（应 ≥2）：%#v", body["known_models"])
		}
		if got := mustSessionModel(t, store, sid); got != updateModelSeed {
			t.Fatalf("假名被拒后库里 model=%q，期望保持 %q（说明坏值还是落库了）", got, updateModelSeed)
		}
	})

	t.Run("只有大小写不同", func(t *testing.T) {
		_, _, sid, h := newUpdateModelFixture(t)
		wrongCase := strings.ToUpper(updateModelTarget) // ORNITH-1.5-35B

		rec := doUpdateModel(t, h, sid, `{"model":"`+wrongCase+`"}`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("大小写不一致应 400（逐字不同就路由不到），实得 %d", rec.Code)
		}
		body := decodeUpdateModelBody(t, rec)
		if sug, _ := body["suggestion"].(string); sug != updateModelTarget {
			t.Fatalf("大小写纠正建议=%q，期望 %q", sug, updateModelTarget)
		}
	})

	t.Run("空名与纯空白", func(t *testing.T) {
		_, store, sid, h := newUpdateModelFixture(t)
		for _, body := range []string{`{}`, `{"model":""}`, `{"model":"   "}`} {
			rec := doUpdateModel(t, h, sid, body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("body=%s 应 400，实得 %d（body=%q）", body, rec.Code, rec.Body.String())
			}
			if got := mustSessionModel(t, store, sid); got != updateModelSeed {
				t.Fatalf("body=%s 被拒后库里 model=%q，期望 %q", body, got, updateModelSeed)
			}
		}
	})
}

// ③ 坏 JSON ⇒ 400，且不得落库（改前 `_ = Decode` 会把 model 写成空串）。
func TestUpdateModelRejectsBadJSONWithoutWrite(t *testing.T) {
	_, store, sid, h := newUpdateModelFixture(t)

	for _, body := range []string{`{"model":`, `not-json-at-all`, `{"model":123}`, ``} {
		rec := doUpdateModel(t, h, sid, body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("坏体 %q 应 400，实得 %d（body=%q）", body, rec.Code, rec.Body.String())
		}
		// 必须是「JSON 解不动」这条路给的 400，而不是恰好因为 model 落到空串
		// （两条路文案不同；只断言 400 会让 decode 分支即使被改回 `_ =` 也照样绿）。
		if !strings.Contains(rec.Body.String(), "JSON") {
			t.Fatalf("坏体 %q 的 400 不是 decode 失败那条路给的：%q", body, rec.Body.String())
		}
		if got := mustSessionModel(t, store, sid); got != updateModelSeed {
			t.Fatalf("坏体 %q 之后库里 model=%q，期望 %q（坏 JSON 不得触库）", body, got, updateModelSeed)
		}
	}
}

// ④ 会话不存在 ⇒ 404（改前 UPDATE 命中 0 行不报错，回 200 {"ok":true}）。
func TestUpdateModelMissingSessionReturns404(t *testing.T) {
	_, store, _, h := newUpdateModelFixture(t)
	missing := "chat_19700101_000000_000000"

	rec := doUpdateModel(t, h, missing, `{"model":"`+updateModelTarget+`"}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("不存在的会话应 404，实得 %d（body=%q）", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "不存在") {
		t.Fatalf("404 文案没说清“会话不存在”：%q", rec.Body.String())
	}
	if _, err := store.GetSession(missing); err == nil {
		t.Fatalf("夹具异常：%s 竟然存在", missing)
	}
}
