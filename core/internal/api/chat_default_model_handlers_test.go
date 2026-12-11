package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// 判据：UI 与 CLI 同源 —— POST 写进 chat-default-model.json，GET 读回来是同一个名字。
// 为什么要测：桌面端入口是「第二个人手」，若它自己存一份，就会出现
// “UI 显示 A、实际对话用 B” 这种最难查的错位（本仓老教训：两份真源必歪）。
func TestChatDefaultModelAPI(t *testing.T) {
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	resetDefaultChatModelCache()

	h := &ChatHandlers{}

	// ① 写
	body, _ := json.Marshal(map[string]string{"model": "TestModel-v1"})
	req := httptest.NewRequest(http.MethodPost, "/api/chat/default-model", bytes.NewReader(body))
	w := httptest.NewRecorder()
	h.SetChatDefaultModel(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST rc=%d body=%s", w.Code, w.Body.String())
	}

	// ② 读
	req2 := httptest.NewRequest(http.MethodGet, "/api/chat/default-model", nil)
	w2 := httptest.NewRecorder()
	h.GetChatDefaultModel(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("GET rc=%d", w2.Code)
	}
	var got map[string]any
	if err := json.Unmarshal(w2.Body.Bytes(), &got); err != nil {
		t.Fatalf("GET 不是 JSON: %v", err)
	}
	if got["model"] != "TestModel-v1" {
		t.Fatalf("读回来的默认模型不对: %v", got["model"])
	}
	if got["from_file"] != true {
		t.Fatalf("应标 from_file=true: %v", got["from_file"])
	}

	// ③ 清除 ⇒ 回落到非文件来源
	body2, _ := json.Marshal(map[string]any{"clear": true})
	req3 := httptest.NewRequest(http.MethodPost, "/api/chat/default-model", bytes.NewReader(body2))
	w3 := httptest.NewRecorder()
	h.SetChatDefaultModel(w3, req3)
	if w3.Code != http.StatusOK {
		t.Fatalf("clear rc=%d", w3.Code)
	}
	var got3 map[string]any
	_ = json.Unmarshal(w3.Body.Bytes(), &got3)
	if got3["cleared"] != true {
		t.Fatalf("clear 未生效: %v", got3)
	}

	// ④ 空 model 且不 clear ⇒ 400（不许静默写空）
	body3, _ := json.Marshal(map[string]any{"model": "  "})
	req4 := httptest.NewRequest(http.MethodPost, "/api/chat/default-model", bytes.NewReader(body3))
	w4 := httptest.NewRecorder()
	h.SetChatDefaultModel(w4, req4)
	if w4.Code != http.StatusBadRequest {
		t.Fatalf("空 model 应 400，got %d", w4.Code)
	}
}
