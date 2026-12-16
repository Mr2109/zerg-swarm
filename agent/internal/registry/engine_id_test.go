package registry

import (
	"strings"
	"testing"
)

// 显式 engine 优先于 backend —— 这是新写法的正路。
func TestEngineIDExplicitWins(t *testing.T) {
	m := &ModelEntry{Backend: "llama-server", Engine: "rec-mlx"}
	id, err := m.EngineIDOf()
	if err != nil {
		t.Fatalf("显式 engine 却被拒：%v", err)
	}
	if id != "rec-mlx" {
		t.Fatalf("期望 rec-mlx，实际 %q", id)
	}
}

// 没写 engine 的老登记册按 backend 映射，行为不变。
func TestEngineIDBackendCompat(t *testing.T) {
	cases := map[string]string{
		"llama-server": "llama",
		"ds4-server":   "ds4",
		"cmd-only":     "raw",
	}
	for backend, want := range cases {
		m := &ModelEntry{Backend: backend}
		id, err := m.EngineIDOf()
		if err != nil {
			t.Fatalf("backend=%s 映射失败：%v", backend, err)
		}
		if id != want {
			t.Fatalf("backend=%s 期望 %s，实际 %q", backend, want, id)
		}
	}
}

// 两者都没有 ⇒ 报错，不许猜默认引擎。
func TestEngineIDMissingFails(t *testing.T) {
	_, err := (&ModelEntry{}).EngineIDOf()
	if err == nil || !strings.Contains(err.Error(), "未声明") {
		t.Fatalf("两者皆无：期望报「未声明」，实际 %v", err)
	}
}

// 认不得的 backend ⇒ 报错并提示可以显式写 engine。
func TestEngineIDUnknownBackendFails(t *testing.T) {
	_, err := (&ModelEntry{Backend: "vllm-server"}).EngineIDOf()
	if err == nil || !strings.Contains(err.Error(), "对应不到已知引擎") {
		t.Fatalf("未知 backend：期望报错，实际 %v", err)
	}
}

// 空条目不 panic。
func TestEngineIDNilEntry(t *testing.T) {
	var m *ModelEntry
	if _, err := m.EngineIDOf(); err == nil {
		t.Fatal("空条目：期望报错")
	}
}
