package gateway

import (
	"net/http"
	"testing"
)

// 三级会话键的单测（设计 v1.7 §二 · 缺口 Q-215 的另一半）——正 3 负 3。

// 正 1：显式头 `X-Zerg-Session` 优先（比体里的会话号更优先）。
func TestDeriveSessionKeyExplicitHeaderWins(t *testing.T) {
	h := http.Header{sessionHeaderName: []string{"explicit-1"}}
	body := []byte(`{"model":"m","session_id":"from-body"}`)
	if got := deriveSessionKey(h, body); got != "explicit-1" {
		t.Fatalf("显式头应优先 ⇒ 期望 explicit-1，实得 %q", got)
	}
}

// 负 1：无头时取体里的会话号（**既有行为逐字不变** ✓）。
func TestDeriveSessionKeyFromBody(t *testing.T) {
	for _, key := range []string{"session_id", "session", "llm_request_id"} {
		body := []byte(`{"model":"m","` + key + `":"body-1"}`)
		if got := deriveSessionKey(http.Header{}, body); got != "body-1" {
			t.Fatalf("%s 应从体里取 ⇒ 期望 body-1，实得 %q", key, got)
		}
	}
}

// 正 2：隐式键 —— 同 model + 同**首条用户消息**（含空白/换行差异 ✓ 规范化）⇒ 同键，带 imp- 前缀。
// ★ 2026-11-03 契约变更：种子从 system 改为首条用户消息（system 每轮变 ⇒ 会跳机）。
func TestImplicitKeyStableAndNormalized(t *testing.T) {
	a := []byte(`{"model":"example-35b-v2","messages":[{"role":"system","content":"A"},{"role":"user","content":"写一个 函数"}]}`)
	b := []byte(`{"model":"example-35b-v2","messages":[{"role":"system","content":"B 完全不同"},{"role":"user","content":"  写一个\n函数\t "}]}`)
	ka, kb := deriveSessionKey(http.Header{}, a), deriveSessionKey(http.Header{}, b)
	if ka == "" || kb == "" {
		t.Fatalf("隐式键不该为空：ka=%q kb=%q", ka, kb)
	}
	if ka != kb {
		t.Fatalf("同 model + 同用户消息（system 不同、仅空白差异）应同键：%q vs %q", ka, kb)
	}
	if len(ka) < 5 || ka[:4] != implicitKeyPrefix {
		t.Fatalf("隐式键应带前缀 %q，实得 %q", implicitKeyPrefix, ka)
	}
}

// 负 2：system 不同 ⇒ 键不同（不许把不同会话粘到一起）。
func TestImplicitKeyDiffersBySystem(t *testing.T) {
	a := []byte(`{"model":"m","messages":[{"role":"system","content":"A"}]}`)
	b := []byte(`{"model":"m","messages":[{"role":"system","content":"B"}]}`)
	if deriveSessionKey(http.Header{}, a) == deriveSessionKey(http.Header{}, b) {
		t.Fatalf("不同 system 不该同键")
	}
}

// 负 3：不同 model ⇒ 键不同（模型换了不该复用绑定）。
func TestImplicitKeyDiffersByModel(t *testing.T) {
	a := []byte(`{"model":"m1","messages":[{"role":"system","content":"same"}]}`)
	b := []byte(`{"model":"m2","messages":[{"role":"system","content":"same"}]}`)
	if deriveSessionKey(http.Header{}, a) == deriveSessionKey(http.Header{}, b) {
		t.Fatalf("不同 model 不该同键")
	}
}

// 负 4：**两种种子都取不到 ⇒ 空键**（不启用粘性 —— 绝不臆造会话 ✓）。
// ★ 2026-11-03 契约变更：只有 user 一条也**能**出键了（这正是修跳机要的能力），
// 所以「仅 user」不再属于空键清单；空键只剩「user 与 system 均无有效文本」。
func TestImplicitKeyEmptyWithoutSystem(t *testing.T) {
	cases := [][]byte{
		[]byte(`{"model":"m","messages":[{"role":"user","content":"   "}]}`),
		[]byte(`{"model":"m","messages":[{"role":"system","content":"   "}]}`),
		[]byte(`{"model":"m","system":""}`),
		[]byte(`not-json`),
		[]byte(``),
	}
	for _, body := range cases {
		if got := deriveSessionKey(http.Header{}, body); got != "" {
			t.Fatalf("两种种子均无有效文本应返回空键，实得 %q（体=%s）", got, body)
		}
	}
	// 正控 1：仅 user（无 system）也必须能出键 —— 这是子代理不跳机的前提。
	if got := deriveSessionKey(http.Header{}, []byte(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`)); got == "" {
		t.Fatalf("仅有 user 消息时应能出键")
	}
	// 正控 2：内容数组形状的 system 也要能取到
	arr := []byte(`{"model":"m","messages":[{"role":"system","content":[{"type":"text","text":"S"}]}]}`)
	if deriveSessionKey(http.Header{}, arr) == "" {
		t.Fatalf("数组形状的 system 应能推导出键")
	}
}

// TestImplicitSessionKeyStableByFirstUserMessage 守「子代理不跳机」的根：
// 同一任务原文 + 不同的 system 提示 ⇒ 必须得到**同一个**键。
// 修前取 system 当种子 ⇒ 每轮换键 ⇒ 每次重新绑定 ⇒ 在 edge-node 与本机之间来回跳。
func TestImplicitSessionKeyStableByFirstUserMessage(t *testing.T) {
	b1 := []byte(`{"model":"example-35b-v2","messages":[{"role":"system","content":"you are A"},{"role":"user","content":"写一个脱敏函数"}]}`)
	b2 := []byte(`{"model":"example-35b-v2","messages":[{"role":"system","content":"you are B (changed!)"},{"role":"user","content":"写一个脱敏函数"}]}`)
	k1, k2 := implicitSessionKey(b1), implicitSessionKey(b2)
	if k1 == "" || k2 == "" {
		t.Fatalf("应产出键，实得 k1=%q k2=%q", k1, k2)
	}
	if k1 != k2 {
		t.Fatalf("同一任务换了 system 就换键（这正是跳机的病根）: %q vs %q", k1, k2)
	}
	// 不同任务 ⇒ 不同键
	b3 := []byte(`{"model":"example-35b-v2","messages":[{"role":"user","content":"另一件事"}]}`)
	if implicitSessionKey(b3) == k1 {
		t.Fatalf("不同任务不该同键")
	}
	// 无 user ⇒ 退化到 system（既有行为不破）
	b4 := []byte(`{"model":"m","messages":[{"role":"system","content":"only system"}]}`)
	if implicitSessionKey(b4) == "" {
		t.Fatalf("无 user 时应退化到 system 键")
	}
	// 两者都没有 ⇒ 空（不臆造）
	if got := implicitSessionKey([]byte(`{"model":"m","messages":[]}`)); got != "" {
		t.Fatalf("无种子应返回空串，实得 %q", got)
	}
}
