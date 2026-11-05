// chat_send_host_test.go —— `GAP-20261026-01` 的回归牙：`zerg chat send --host <机名>`。
//
// 缺口现读形态（要治的病）：`--model` 跨机同名模型时被路由到**没装它的那台**
// （backend edge-node · `model not available` ⇒ 502），且**不点名是哪台**、也不回落有它的那台。
// 本件按三条硬约束各钉一格：
//
//	① `--host <机>` 给了 ⇒ 本轮请求体**逐字**带 `machine=<机>`（钉住 · 不换）；
//	② `--host <机>` 而该机没装目标模型 ⇒ rc=1 · **零 `/send` 请求** · 文案点名 机名＋模型名＋确有它的机器；
//	③ `--host <不存在的机>` ⇒ rc=2（用法错）· **零请求** · 文案点名该机名并列出已知机群。
//
// ★ ②③ 都在**发请求之前**判掉（读路由表，不赌服务端）—— 否则「静默打错机」会以 502 的形态
// 回到用户脸上，正是缺口要消掉的那一格。
package main

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const (
	cshSid     = "chat_20261105_120000_ab12cd"
	cshShared  = "shared-9b"   // Mr2109 ＋ edge-node 都装了（同名跨机那一格）
	cshMsOnly  = "ms-only-9b"  // 只有 Mr2109 装了（缺口的受害模型）
	cshBadHost = "nowhere-box" // 路由表里不存在的机名
	cshFleet   = `models:
  shared-9b:
    - host: Mr2109
      backend: llama-server
      file: /tmp/shared.gguf
      mem_gb: 8
    - host: edge-node
      backend: llama-server
      file: /data/shared.gguf
      mem_gb: 8
  ms-only-9b:
    - host: Mr2109
      backend: llama-server
      file: /tmp/ms-only.gguf
      mem_gb: 6
`
)

type cshStub struct {
	mu       sync.Mutex
	model    string
	sends    int
	lastBody map[string]any
	srv      *httptest.Server
}

// cshStart —— 桩主控：会话读面 + `/send`（SSE 一帧 done）。**所有** `/send` 都记账。
func cshStart(t *testing.T, model string) *cshStub {
	t.Helper()
	st := &cshStub{model: model}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/chat/sessions/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/chat/sessions/")
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(rest, "/send") {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			st.mu.Lock()
			st.sends++
			st.lastBody = body
			st.mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("event: done\ndata: {\"message_id\":\"msg_host_1\",\"content\":\"2\",\"input_tokens\":1,\"output_tokens\":1}\n\n"))
			return
		}
		if rest != cshSid {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"chat: 会话不存在"}`))
			return
		}
		st.mu.Lock()
		cur := st.model
		st.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"session":  map[string]any{"id": cshSid, "title": "gap-host", "model": cur, "machine": "Mr2109"},
			"messages": []map[string]any{},
		})
	})
	st.srv = httptest.NewServer(mux)
	t.Cleanup(st.srv.Close)
	port := st.srv.Listener.Addr().(*net.TCPAddr).Port
	t.Setenv("ZERG_PORT", strconv.Itoa(port))
	t.Setenv("ZERG_STATE_DIR", t.TempDir())

	fleet := filepath.Join(t.TempDir(), "fleet.yaml")
	if err := os.WriteFile(fleet, []byte(cshFleet), 0o644); err != nil {
		t.Fatalf("写路由表桩失败：%v", err)
	}
	t.Setenv("ZERG_FLEET_YAML", fleet)
	return st
}

func (st *cshStub) stats() (int, map[string]any) {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.sends, st.lastBody
}

// cshRunSend —— 按命令行同一组旗标直调 `cmdChatSend`（非 TTY ⇒ 非流式）。
func cshRunSend(t *testing.T, host string) (int, string, string) {
	t.Helper()
	inv := &invocation{
		path: []string{"chat", "send"},
		args: []string{"1+1"},
		kv:   map[string][]string{"--session": {cshSid}},
	}
	if host != "" {
		inv.kv["--host"] = []string{host}
	}
	var out, errOut bytes.Buffer
	rc := cmdChatSend(inv, &out, &errOut)
	return rc, out.String(), errOut.String()
}

// TestChatSendHostPinsMachine —— ① 给了 `--host` ⇒ 请求体逐字带 machine。
func TestChatSendHostPinsMachine(t *testing.T) {
	st := cshStart(t, cshShared)
	rc, out, errOut := cshRunSend(t, "edge-node")
	if rc != 0 {
		t.Fatalf("钉机名正常时应 rc=0，实得 %d\nstderr=%s", rc, errOut)
	}
	sends, body := st.stats()
	if sends != 1 {
		t.Fatalf("应恰好一个 /send 请求，实得 %d", sends)
	}
	if got, _ := body["machine"].(string); got != "edge-node" {
		t.Fatalf("请求体 machine 应为 %q，实得 %v（整包 %v）", "edge-node", body["machine"], body)
	}
	if !strings.Contains(out, "2") {
		t.Fatalf("正文应出 done.content，实得 %q", out)
	}
	if !strings.Contains(errOut, "本例钉机 edge-node") && !strings.Contains(errOut, "钉机 edge-node") {
		t.Fatalf("人面要点名本轮钉了哪台，实得 %q", errOut)
	}
}

// TestChatSendHostLackingModelFailsNamed —— ② 该机没装 ⇒ rc=1 · 零请求 · 点名机器/模型/有它的机器。
func TestChatSendHostLackingModelFailsNamed(t *testing.T) {
	st := cshStart(t, cshMsOnly)
	rc, _, errOut := cshRunSend(t, "edge-node")
	if rc != 1 {
		t.Fatalf("该机没装该模型应 rc=1（不是静默成功，也不是用法错），实得 %d\nstderr=%s", rc, errOut)
	}
	for _, want := range []string{"edge-node", cshMsOnly, "Mr2109", "不静默换机"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("报错要点名 %q，实得 %q", want, errOut)
		}
	}
	if sends, _ := st.stats(); sends != 0 {
		t.Fatalf("该机没装仍发了 %d 个 /send（应在发请求之前就退）", sends)
	}
}

// TestChatSendHostUnknownIsUsageError —— ③ 不存在的机名 ⇒ rc=2 · 零请求 · 列出已知机群。
func TestChatSendHostUnknownIsUsageError(t *testing.T) {
	st := cshStart(t, cshShared)
	rc, _, errOut := cshRunSend(t, cshBadHost)
	if rc != 2 {
		t.Fatalf("不存在的机名应 rc=2，实得 %d\nstderr=%s", rc, errOut)
	}
	for _, want := range []string{cshBadHost, "Mr2109", "edge-node"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("报错要点名 %q，实得 %q", want, errOut)
		}
	}
	if sends, _ := st.stats(); sends != 0 {
		t.Fatalf("不存在的机名仍发了 %d 个 /send（应零请求拒绝）", sends)
	}
}
