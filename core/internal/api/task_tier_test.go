package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestSideEffectFromKind(t *testing.T) {
	cases := []struct {
		kind      string
		want      bool
		wantError bool
	}{
		{"do", true, false},
		{"check", false, false},
		{"done", false, false},
		{"unknown_kind", false, true},
	}
	for _, c := range cases {
		got, err := SideEffectFromKind(c.kind)
		if got != c.want {
			t.Errorf("kind %q: got %v, want %v", c.kind, got, c.want)
		}
		if c.wantError && err == nil {
			t.Errorf("kind %q: expected error, got nil", c.kind)
		}
		if !c.wantError && err != nil {
			t.Errorf("kind %q: unexpected error: %v", c.kind, err)
		}
	}
}

func TestTaskTierFields(t *testing.T) {
	taskType := reflect.TypeOf(Task{})

	// 1. 字段存在性
	want := map[string]string{
		"Tier":          "json",
		"PreemptReason": "json",
		"AgingBumps":    "json",
		"PreemptCount":  "json",
	}
	for name, tagKey := range want {
		f, ok := taskType.FieldByName(name)
		if !ok {
			t.Fatalf("field %s not found on Task", name)
		}
		if f.Tag.Get(tagKey) == "" {
			t.Fatalf("field %s has no %s tag", name, tagKey)
		}
	}

	// 2. json tag 值正确
	tagMap := map[string]string{
		"Tier":          "tier,omitempty",
		"PreemptReason": "preempt_reason,omitempty",
		"AgingBumps":    "aging_bumps,omitempty",
		"PreemptCount":  "preempt_count,omitempty",
	}
	for name, wantTag := range tagMap {
		f, _ := taskType.FieldByName(name)
		if f.Tag.Get("json") != wantTag {
			t.Errorf("field %s json tag: got %q, want %q", name, f.Tag.Get("json"), wantTag)
		}
	}

	// 3. 零值兼容：非空值序列化含正确 key
	task := Task{
		Tier:          "P3",
		PreemptReason: "aging",
		AgingBumps:    2,
		PreemptCount:  1,
	}
	data, err := json.Marshal(task)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	got := map[string]any{}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	checkKeys := []string{"tier", "preempt_reason", "aging_bumps", "preempt_count"}
	for _, key := range checkKeys {
		if _, ok := got[key]; !ok {
			t.Errorf("serialized JSON missing key %q", key)
		}
	}

	// 4. 零值兼容：零值时 omitempty 不输出 key
	zero := Task{}
	data, err = json.Marshal(zero)
	if err != nil {
		t.Fatalf("marshal zero: %v", err)
	}
	got = map[string]any{}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal zero: %v", err)
	}
	for _, key := range checkKeys {
		if _, ok := got[key]; ok {
			t.Errorf("zero-value Task serialized key %q, want omitted", key)
		}
	}
}

func TestExternalP0Rejected(t *testing.T) {
	h := newTestHandlers()
	h.Scheduler = newQueueTestScheduler(t, 0)

	// Case 1: external + tier=P0 ⇒ 400 TIER_P0_FORBIDDEN
	body := `{"description":"p0 rejection test","type":"external","tier":"P0","kind":"do"}`
	req := httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.SubmitTaskHandler(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("P0 rejected: expected 400, got %d body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Error struct {
			Type string `json:"type"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal error response: %v", err)
	}
	if resp.Error.Type != "TIER_P0_FORBIDDEN" {
		t.Errorf("P0 rejected: expected TIER_P0_FORBIDDEN, got %q", resp.Error.Type)
	}

	// Case 2: invalid kind ⇒ 400 INVALID_KIND
	body = `{"description":"invalid kind test","type":"external","kind":"invalid_kind_xyz"}`
	req = httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	h.SubmitTaskHandler(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid kind: expected 400, got %d body=%s", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal error response: %v", err)
	}
	if resp.Error.Type != "INVALID_KIND" {
		t.Errorf("invalid kind: expected INVALID_KIND, got %q", resp.Error.Type)
	}
}
